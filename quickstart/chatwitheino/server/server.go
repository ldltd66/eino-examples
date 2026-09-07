/*
 * Copyright 2026 CloudWeGo Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// 本文件实现了 chatwitheino 的 HTTP 服务层。
// 基于 Hertz Web 框架和 ADK TurnLoop 提供完整的 Web 应用：
// 会话管理、流式对话（SSE）、中断恢复审批、文档上传、全链路追踪。
// TurnLoop 支持抢占（preempt）和终止（abort）当前轮次的处理。
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	hserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/google/uuid"
	"github.com/hertz-contrib/sse"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	commontool "github.com/cloudwego/eino-examples/adk/common/tool"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/a2ui"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/mem"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
)

func init() {
	schema.RegisterName[ChatItem]("chatwitheino_chat_item")
	schema.RegisterName[commontool.ApprovalResult]("chatwitheino_approval_result")
}

// ChatItem 是 TurnLoop 的 item 类型。
// 每条用户消息或审批决定都以一个 ChatItem 推入循环。
type ChatItem struct {
	Query          string                     // 用户消息文本（审批 item 为空）
	ApprovalResult *commontool.ApprovalResult // 非空表示该 item 携带审批决定
	InterruptID    string                     // 本条审批决定要恢复的中断 ID
}

// errInterrupted 由 OnAgentEvents 在 Agent 需要人工审批被中断时返回，
// TurnLoop 会以它作为 ExitReason 退出。
var errInterrupted = errors.New("agent interrupted for approval")

// Config 持有 HTTP 服务器的全部依赖。
type Config[M adk.MessageType] struct {
	Agent           adk.TypedAgent[M]
	CheckPointStore adk.CheckPointStore
	Store           *mem.Store[M]
	WorkspaceDir    string
	ProjectRoot     string // 允许 Agent 探索的代码库根目录
	ExamplesDir     string // eino-examples 仓库根目录（供示例搜索）
	Port            string
}

// Server 用聊天路由包装 Hertz HTTP 服务器。
type Server[M adk.MessageType] struct {
	cfg        Config[M]
	turnStates sync.Map // sessionID → *sessionTurnState
}

// New 根据配置创建 Server 实例，并使用带删除标记的 CheckPointStore 包装器。
func New[M adk.MessageType](cfg Config[M]) *Server[M] {
	cfg.CheckPointStore = withDeleteCheckpointStore(cfg.CheckPointStore)
	return &Server[M]{cfg: cfg}
}

// deleteCheckpointStore 是支持删除操作的检查点存储包装器。
type deleteCheckpointStore struct {
	mu         sync.Mutex
	inner      adk.CheckPointStore
	tombstones map[string]struct{}
}

// withDeleteCheckpointStore 包装 CheckPointStore，
// 使 Delete 操作在底层存储不支持删除时也能生效（通过 tombstone 标记）。
func withDeleteCheckpointStore(store adk.CheckPointStore) adk.CheckPointStore {
	if store == nil {
		return nil
	}
	return &deleteCheckpointStore{
		inner:      store,
		tombstones: map[string]struct{}{},
	}
}

// Get 读取检查点；已删除的检查点视为不存在。
func (s *deleteCheckpointStore) Get(ctx context.Context, checkPointID string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, deleted := s.tombstones[checkPointID]; deleted {
		return nil, false, nil
	}
	return s.inner.Get(ctx, checkPointID)
}

// Set 写入检查点并清除其删除标记。
func (s *deleteCheckpointStore) Set(ctx context.Context, checkPointID string, checkPoint []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tombstones, checkPointID)
	return s.inner.Set(ctx, checkPointID, checkPoint)
}

// Delete 删除检查点：底层支持删除则直接删除，否则使用 tombstone 标记屏蔽。
func (s *deleteCheckpointStore) Delete(ctx context.Context, checkPointID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if deleter, ok := s.inner.(adk.CheckPointDeleter); ok {
		return deleter.Delete(ctx, checkPointID)
	}
	s.tombstones[checkPointID] = struct{}{}
	return nil
}

// iterEnvelope 把事件迭代器从 OnAgentEvents 传递给 HTTP 处理器。
// 带 done 通道可以保证即使抢占替换了会话通道，处理器也总能
// 把结果送回正确的 OnAgentEvents 调用。
type iterEnvelope[M adk.MessageType] struct {
	events  *adk.AsyncIterator[*adk.TypedAgentEvent[M]]
	history []M
	done    chan iterResult[M]
}

// iterResult 承载 HTTP 处理器返回给 OnAgentEvents 的处理结果。
type iterResult[M adk.MessageType] struct {
	lastContent   string
	intermediates []M // 需要持久化的工具调用 + 工具结果消息
	interruptID   string
	msgIdx        int
	err           error
}

// sessionTurnState 保存单个会话的 TurnLoop 与事件桥接通道。
type sessionTurnState[M adk.MessageType] struct {
	mu          sync.Mutex
	loop        *adk.TurnLoop[*ChatItem, M]
	iterReady   chan iterEnvelope[M] // OnAgentEvents → HTTP 处理器
	iterDone    chan iterResult[M]   // HTTP 处理器 → OnAgentEvents
	handlerDone chan struct{}        // 关闭以通知之前的处理器在抢占时退出
}

// getTurnState 获取会话的 turn 状态，不存在时自动创建。
func (s *Server[M]) getTurnState(sessionID string) *sessionTurnState[M] {
	val, _ := s.turnStates.LoadOrStore(sessionID, &sessionTurnState[M]{})
	return val.(*sessionTurnState[M])
}

// startLoopCleanup 启动一个后台协程等待循环退出（因错误或 item 耗尽），
// 并把 ts.loop 置空，使下一次 handleChat 创建新循环而不是尝试抢占已死的循环。
func (s *Server[M]) startLoopCleanup(ts *sessionTurnState[M], loop *adk.TurnLoop[*ChatItem, M], sessionID string) {
	go func() {
		result := loop.Wait()
		ts.mu.Lock()
		if ts.loop == loop {
			ts.loop = nil
		}
		ts.mu.Unlock()
		if result.ExitReason != nil {
			log.Printf("[loop] session=%s exited with error: %v", sessionID, result.ExitReason)
		} else {
			log.Printf("[loop] session=%s exited cleanly", sessionID)
		}
	}()
}

// Spin 启动 HTTP 服务（阻塞），注册全部路由处理器。
func (s *Server[M]) Spin() {
	host := os.Getenv("HOST")
	if host == "" {
		// Web 快速开始示例没有鉴权；默认仅绑定本地地址。
		host = "127.0.0.1"
	}
	h := hserver.Default(hserver.WithHostPorts(host + ":" + s.cfg.Port))

	h.GET("/", func(ctx context.Context, c *app.RequestContext) {
		data, err := os.ReadFile("static/index.html")
		if err != nil {
			c.JSON(consts.StatusNotFound, map[string]string{"error": "index.html not found"})
			return
		}
		c.Data(consts.StatusOK, "text/html; charset=utf-8", data)
	})

	h.POST("/sessions", func(ctx context.Context, c *app.RequestContext) {
		id := uuid.New().String()
		if _, err := s.cfg.Store.GetOrCreate(id); err != nil {
			c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		c.JSON(consts.StatusOK, map[string]string{"id": id})
	})

	h.GET("/sessions", func(ctx context.Context, c *app.RequestContext) {
		metas, err := s.cfg.Store.List()
		if err != nil {
			c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if metas == nil {
			metas = []mem.SessionMeta{}
		}
		c.JSON(consts.StatusOK, metas)
	})

	h.DELETE("/sessions/:id", func(ctx context.Context, c *app.RequestContext) {
		id := c.Param("id")
		// 停止该会话正在运行的循环。
		ts := s.getTurnState(id)
		ts.mu.Lock()
		if ts.loop != nil {
			ts.loop.Stop(adk.WithImmediate())
			ts.loop = nil
		}
		ts.mu.Unlock()

		if err := s.cfg.Store.Delete(id); err != nil {
			c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.turnStates.Delete(id)
		c.Status(consts.StatusNoContent)
	})

	h.POST("/sessions/:id/chat", func(ctx context.Context, c *app.RequestContext) {
		s.handleChat(ctx, c)
	})

	h.GET("/sessions/:id/render", func(ctx context.Context, c *app.RequestContext) {
		s.handleRender(ctx, c)
	})

	h.POST("/sessions/:id/approve", func(ctx context.Context, c *app.RequestContext) {
		s.handleApprove(ctx, c)
	})

	h.POST("/sessions/:id/abort", func(ctx context.Context, c *app.RequestContext) {
		s.handleAbort(ctx, c)
	})

	h.POST("/sessions/:id/docs", func(ctx context.Context, c *app.RequestContext) {
		s.handleUpload(ctx, c)
	})

	h.Spin()
}

type chatRequest struct {
	Message string `json:"message"`
}

type approveRequest struct {
	Approved bool   `json:"approved"`
	Reason   string `json:"reason,omitempty"`
}

func (s *Server[M]) handleRender(_ context.Context, c *app.RequestContext) {
	id := c.Param("id")
	sess, err := s.cfg.Store.GetOrCreate(id)
	if err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var buf bytes.Buffer
	if err := a2ui.RenderHistory(&buf, id, sess.GetMessages()); err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.Data(consts.StatusOK, "application/x-ndjson", buf.Bytes())
}

// handleChat 处理新的聊天消息。
// 为会话创建或复用 TurnLoop，若已有循环在运行则通过 preempt 抢占取消当前轮次。
// 用户消息由 GenInput 回调持久化（不在此处），以保证会话历史顺序的正确性。
func (s *Server[M]) handleChat(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")

	body, _ := c.Body()
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil || req.Message == "" {
		c.JSON(consts.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}

	log.Printf("[chat] session=%s msg=%q", id, req.Message)

	sess, err := s.cfg.Store.GetOrCreate(id)
	if err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	item := &ChatItem{Query: req.Message}

	ts := s.getTurnState(id)

	// 每个处理器持有自己的本地 iterReady 通道引用和 handlerDone 通道，
	// 避免多次抢占并发替换 ts 上的通道时产生竞态。
	var localIterReady chan iterEnvelope[M]
	var localHandlerDone chan struct{}

	ts.mu.Lock()
	if ts.loop != nil {
		// 循环存在——尝试以抢占方式（AfterToolCalls 安全点）推送。
		loop := ts.loop
		log.Printf("[chat] session=%s preempting current turn", id)
		// 通知正在 iterReady 上等待的旧处理器退出。
		if ts.handlerDone != nil {
			close(ts.handlerDone)
		}
		ts.iterReady = make(chan iterEnvelope[M], 1)
		ts.iterDone = make(chan iterResult[M], 1)
		ts.handlerDone = make(chan struct{})
		localIterReady = ts.iterReady
		localHandlerDone = ts.handlerDone
		ts.mu.Unlock()
		ok, _ := loop.Push(item, adk.WithPreempt[*ChatItem, M](adk.AfterToolCalls))
		if !ok {
			// 循环已停止（例如上一轮出错）——新建一个循环。
			log.Printf("[chat] session=%s loop was dead, creating new loop", id)
			ts.mu.Lock()
			loop = s.newLoop(sess, id, false)
			ts.loop = loop
			ts.iterReady = make(chan iterEnvelope[M], 1)
			ts.iterDone = make(chan iterResult[M], 1)
			ts.handlerDone = make(chan struct{})
			localIterReady = ts.iterReady
			localHandlerDone = ts.handlerDone
			ts.mu.Unlock()
			loop.Push(item)
			loop.Run(context.Background())
			s.startLoopCleanup(ts, loop, id)
		}
	} else {
		// 当前无循环——新建一个。
		loop := s.newLoop(sess, id, false)
		ts.loop = loop
		ts.iterReady = make(chan iterEnvelope[M], 1)
		ts.iterDone = make(chan iterResult[M], 1)
		ts.handlerDone = make(chan struct{})
		localIterReady = ts.iterReady
		localHandlerDone = ts.handlerDone
		ts.mu.Unlock()
		loop.Push(item)
		loop.Run(context.Background())
		s.startLoopCleanup(ts, loop, id)
	}

	// 用户消息在 GenInput 中持久化（此处不落库），以保证会话历史顺序正确：
	// 被抢占轮次的中间消息会在新一代入之前由 OnAgentEvents 完成持久化。

	// 在等待迭代器之前先打开 SSE 流并启动心跳。
	// 抢占期间旧轮次可能需要数十秒才能排空，若一直不写数据，
	// 浏览器/TCP 栈可能判定连接已死，导致后续写入全部静默失败。
	stream := sse.NewStream(c)
	defer func() { _ = c.Flush() }()

	kaStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-kaStop:
				return
			case <-ticker.C:
				_ = stream.Publish(&sse.Event{Data: []byte{}})
			}
		}
	}()

	// 等待 OnAgentEvents 把迭代器送过来。使用本地通道引用，
	// 这样并发抢占替换 ts.iterReady 不会让我们卡在过期通道上。
	var envelope iterEnvelope[M]
	select {
	case envelope = <-localIterReady:
	case <-localHandlerDone:
		// 被更新的抢占取代——本轮已被顶替。
		close(kaStop)
		log.Printf("[chat] session=%s handler superseded by newer preempt", id)
		_ = stream.Publish(&sse.Event{Data: []byte(`{"event":"preempted"}`)})
		return
	case <-time.After(60 * time.Second):
		close(kaStop)
		// 流已打开；改用错误事件而非 JSON 响应体。
		_ = stream.Publish(&sse.Event{Data: []byte(`{"error":"agent did not start in time"}`)})
		return
	}

	lastContent, intermediates, interruptID, finalMsgIdx, streamErr := a2ui.StreamToWriter(
		&sseLineWriter{stream: stream}, id, envelope.history, envelope.events,
	)
	close(kaStop)

	// 把结果送回给当前这封 envelope 对应的同一个 OnAgentEvents。
	envelope.done <- iterResult[M]{
		lastContent:   lastContent,
		intermediates: intermediates,
		interruptID:   interruptID,
		msgIdx:        finalMsgIdx,
		err:           streamErr,
	}

	if streamErr != nil {
		log.Printf("[chat] session=%s stream error: %v", id, streamErr)
	} else if interruptID != "" {
		log.Printf("[chat] session=%s interrupted: id=%s", id, interruptID)
	} else {
		log.Printf("[chat] session=%s done, response=%d chars", id, len(lastContent))
	}
}

// handleApprove 使用用户的审批决策恢复被中断的 Agent 运行。
// 创建一个带检查点/恢复的新 TurnLoop，从中断点继续执行。
func (s *Server[M]) handleApprove(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")

	sess, err := s.cfg.Store.GetOrCreate(id)
	if err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	interruptID := sess.GetPendingInterruptID()
	if interruptID == "" {
		c.JSON(consts.StatusBadRequest, map[string]string{"error": "no pending interrupt for this session"})
		return
	}

	body, _ := c.Body()
	var req approveRequest
	if err := json.Unmarshal(body, &req); err != nil {
		c.JSON(consts.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	var reason *string
	if req.Reason != "" {
		reason = &req.Reason
	}
	result := &commontool.ApprovalResult{Approved: req.Approved, DisapproveReason: reason}

	// 清除待审批中断，避免重复审批返回 400。
	sess.SetPendingInterruptID("")

	log.Printf("[approve] session=%s interruptID=%s approved=%v", id, interruptID, req.Approved)

	// 创建带检查点恢复功能的新循环。
	ts := s.getTurnState(id)
	ts.mu.Lock()
	// 清理旧循环。
	if ts.loop != nil {
		ts.loop.Stop(adk.WithImmediate())
	}
	// 通知旧处理器退出。
	if ts.handlerDone != nil {
		close(ts.handlerDone)
	}
	loop := s.newLoop(sess, id, true)
	ts.loop = loop
	ts.iterReady = make(chan iterEnvelope[M], 1)
	ts.iterDone = make(chan iterResult[M], 1)
	ts.handlerDone = make(chan struct{})
	localIterReady := ts.iterReady
	localHandlerDone := ts.handlerDone
	ts.mu.Unlock()

	// 启动前推入审批 item。
	loop.Push(&ChatItem{
		ApprovalResult: result,
		InterruptID:    interruptID,
	})
	loop.Run(context.Background())
	s.startLoopCleanup(ts, loop, id)

	// 等待迭代器前先打开 SSE 流并启动心跳。
	stream := sse.NewStream(c)
	defer func() { _ = c.Flush() }()

	kaStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-kaStop:
				return
			case <-ticker.C:
				_ = stream.Publish(&sse.Event{Data: []byte{}})
			}
		}
	}()

	// 等待 OnAgentEvents 把迭代器送过来。
	var envelope iterEnvelope[M]
	select {
	case envelope = <-localIterReady:
	case <-localHandlerDone:
		close(kaStop)
		log.Printf("[approve] session=%s handler superseded by newer request", id)
		_ = stream.Publish(&sse.Event{Data: []byte(`{"event":"preempted"}`)})
		return
	case <-time.After(60 * time.Second):
		close(kaStop)
		_ = stream.Publish(&sse.Event{Data: []byte(`{"error":"agent did not start in time"}`)})
		return
	}
	_ = envelope.history // StreamContinue 不使用

	lastContent, newInterruptID, finalMsgIdx, streamErr := a2ui.StreamContinue(
		&sseLineWriter{stream: stream}, id, sess.GetMsgIdx(), envelope.events,
	)
	close(kaStop)

	// 把结果送回给当前这封 envelope 对应的同一个 OnAgentEvents。
	envelope.done <- iterResult[M]{
		lastContent: lastContent,
		interruptID: newInterruptID,
		msgIdx:      finalMsgIdx,
		err:         streamErr,
	}

	if streamErr != nil {
		log.Printf("[approve] session=%s stream error: %v", id, streamErr)
	} else if newInterruptID != "" {
		log.Printf("[approve] session=%s re-interrupted: id=%s", id, newInterruptID)
	} else {
		log.Printf("[approve] session=%s done, response=%d chars", id, len(lastContent))
	}
}

// handleAbort 立即停止会话的当前 TurnLoop。
func (s *Server[M]) handleAbort(_ context.Context, c *app.RequestContext) {
	id := c.Param("id")

	ts := s.getTurnState(id)
	ts.mu.Lock()
	loop := ts.loop
	ts.loop = nil
	ts.mu.Unlock()

	if loop == nil {
		c.JSON(consts.StatusOK, map[string]string{"status": "no active loop"})
		return
	}

	log.Printf("[abort] session=%s stopping loop immediately", id)
	loop.Stop(adk.WithImmediate())
	loop.Wait()
	log.Printf("[abort] session=%s loop stopped", id)

	c.JSON(consts.StatusOK, map[string]string{"status": "aborted"})
}

// newLoop 为会话创建一个新的 TurnLoop。
// 配置了检查点存储时，首个 /chat 的中断会被持久化，后续 /approve 循环可从中断点恢复。
func (s *Server[M]) newLoop(sess *mem.Session[M], sessionID string, withResume bool) *adk.TurnLoop[*ChatItem, M] {
	_ = withResume
	cfg := adk.TurnLoopConfig[*ChatItem, M]{
		GenInput:      s.makeGenInput(sess, sessionID),
		PrepareAgent:  s.makePrepareAgent(),
		OnAgentEvents: s.makeOnAgentEvents(sess, sessionID),
	}
	if s.cfg.CheckPointStore != nil {
		cfg.Store = s.cfg.CheckPointStore
		cfg.CheckpointID = sessionID
		cfg.GenResume = s.makeGenResume()
	}
	return adk.NewTurnLoop(cfg)
}

// makeGenInput 返回 GenInput 回调，根据会话历史和工作区上下文构建 Agent 输入。
// 仅消费首个携带用户消息的 item，用户消息在此处持久化（官方顺序保证）。
func (s *Server[M]) makeGenInput(sess *mem.Session[M], sessionID string) func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], items []*ChatItem) (*adk.GenInputResult[*ChatItem, M], error) {
	return func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], items []*ChatItem) (*adk.GenInputResult[*ChatItem, M], error) {
		// 找出第一个携带查询文本的 item。
		var consumed []*ChatItem
		var remaining []*ChatItem
		var queryItem *ChatItem
		for _, item := range items {
			if queryItem == nil && item.Query != "" {
				queryItem = item
				consumed = append(consumed, item)
			} else {
				remaining = append(remaining, item)
			}
		}
		if queryItem == nil {
			// 没有查询 item——停止循环。
			loop.Stop(adk.WithStopCause("no query items"))
			return &adk.GenInputResult[*ChatItem, M]{
				Input:     &adk.TypedAgentInput[M]{Messages: []M{msgops.NewUser[M]("done")}},
				Remaining: items,
			}, nil
		}

		// 立即持久化用户消息——GenInput 只会在上一轮的 OnAgentEvents
		// 完成其中间消息持久化之后触发，因此会话历史的顺序得到保证。
		userMsg := msgops.NewUser[M](queryItem.Query)
		if appendErr := sess.Append(userMsg); appendErr != nil {
			log.Printf("warn: failed to persist user message: %v", appendErr)
		}

		history := sess.GetMessages()
		runMessages := s.buildRunMessages(sessionID, history)

		log.Printf("[genInput] session=%s query=%q messages=%d", sessionID, queryItem.Query, len(runMessages))

		return &adk.GenInputResult[*ChatItem, M]{
			Input: &adk.TypedAgentInput[M]{
				Messages:        runMessages,
				EnableStreaming: true,
			},
			Consumed:  consumed,
			Remaining: remaining,
		}, nil
	}
}

// makePrepareAgent 返回 PrepareAgent 回调，始终返回相同的 Agent 实例。
func (s *Server[M]) makePrepareAgent() func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], consumed []*ChatItem) (adk.TypedAgent[M], error) {
	return func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], consumed []*ChatItem) (adk.TypedAgent[M], error) {
		return s.cfg.Agent, nil
	}
}

// makeOnAgentEvents 返回 OnAgentEvents 回调，作为 TurnLoop 和 HTTP 处理器之间的桥梁。
// 将事件迭代器发送给 HTTP 处理器，并在其完成后持久化中间消息。
func (s *Server[M]) makeOnAgentEvents(sess *mem.Session[M], sessionID string) func(ctx context.Context, tc *adk.TurnContext[*ChatItem, M], events *adk.AsyncIterator[*adk.TypedAgentEvent[M]]) error {
	return func(ctx context.Context, tc *adk.TurnContext[*ChatItem, M], events *adk.AsyncIterator[*adk.TypedAgentEvent[M]]) error {
		ts := s.getTurnState(sessionID)

		history := sess.GetMessages()

		// 在锁内快照桥接通道，避免与 handleChat 为抢占重建通道发生竞态。
		ts.mu.Lock()
		ready := ts.iterReady
		done := ts.iterDone
		ts.mu.Unlock()

		// 把迭代器发送给 HTTP 处理器。携带 done 通道，
		// 使处理器回复的是本次调用，而不是未来的某次调用。
		select {
		case ready <- iterEnvelope[M]{events: events, history: history, done: done}:
		case <-ctx.Done():
			return ctx.Err()
		}

		// 等待 HTTP 处理器完成消费；同时 select 上 ctx.Done，
		// 避免在一次抢占取代当前处理器时挂死——旧处理器会经由 handlerDone
		// 退出，不会有人再向我们的 done 通道发送数据。
		var result iterResult[M]
		select {
		case result = <-done:
		case <-ctx.Done():
			return ctx.Err()
		}

		// 持久化全部中间消息（助手文本+工具调用、工具结果）。
		// 中间消息已包含最终的助手文本消息（若有），无需再单独保存 lastContent。
		for _, msg := range result.intermediates {
			if appendErr := sess.Append(msg); appendErr != nil {
				log.Printf("warn: failed to persist intermediate message: %v", appendErr)
			}
		}
		if result.interruptID != "" {
			sess.SetPendingInterruptID(result.interruptID)
			sess.SetMsgIdx(result.msgIdx)
			return errInterrupted
		}
		return result.err
	}
}

// makeGenResume 返回 GenResume 回调，处理中断/恢复时的审批 item。
// 从 newItems 中查找审批 item，将其作为恢复目标传入 ResumeParams。
func (s *Server[M]) makeGenResume() func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], canceledItems, unhandledItems, newItems []*ChatItem) (*adk.GenResumeResult[*ChatItem, M], error) {
	return func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, M], canceledItems, unhandledItems, newItems []*ChatItem) (*adk.GenResumeResult[*ChatItem, M], error) {
		// 在 newItems 中查找审批 item。
		var approvalItem *ChatItem
		for _, item := range newItems {
			if item.ApprovalResult != nil {
				approvalItem = item
				break
			}
		}
		if approvalItem == nil {
			return nil, errors.New("no approval item found for resume")
		}

		return &adk.GenResumeResult[*ChatItem, M]{
			ResumeParams: &adk.ResumeParams{
				Targets: map[string]any{approvalItem.InterruptID: approvalItem.ApprovalResult},
			},
			Consumed:  canceledItems,
			Remaining: unhandledItems,
		}, nil
	}
}

// buildRunMessages 在消息前插入一条上下文消息，告知 Agent 项目根目录和会话工作区信息。
// 该消息不会存储在历史记录中。
func (s *Server[M]) buildRunMessages(sessionID string, history []M) []M {
	var lines []string
	lines = append(lines, "[Context]")
	lines = append(lines,
		"IMPORTANT RULES:",
		"  1. Always use filesystem tools to look up real code before answering. Do not guess or make up information.",
		"  2. After using tools (even if they return no results), you MUST write a text response to the user summarizing what you found.",
		"  3. Never end your turn without a text response — tool calls alone are not sufficient.",
		"  4. When asked to build or test code, use the execute tool to run the command.",
		"     Each Go example has its own go.mod. To build an example, run:",
		"       cd <example-dir> && go build ./...",
		"     NEVER assume a build succeeded without actually running it.",
		"  5. When writing or editing a file and then claiming it compiles, you MUST run the build tool to verify.",
	)

	if s.cfg.ProjectRoot != "" {
		lines = append(lines,
			fmt.Sprintf("Project root: %s", s.cfg.ProjectRoot),
			"  IMPORTANT: Always pass the project root as the path argument when using filesystem tools.",
			fmt.Sprintf("  - grep(pattern=\"...\", path=\"%s\")", s.cfg.ProjectRoot),
			fmt.Sprintf("  - glob(pattern=\"%s/**/*.go\")", s.cfg.ProjectRoot),
			fmt.Sprintf("  - read_file(file_path=\"%s/some/file.go\")", s.cfg.ProjectRoot),
			"  grep and glob recurse into ALL subdirectories under the given path.",
			"  Top-level subdirectories of the project root:",
		)
		if entries, err := os.ReadDir(s.cfg.ProjectRoot); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					lines = append(lines, "    - "+filepath.Join(s.cfg.ProjectRoot, e.Name())+"/")
				}
			}
		}
		lines = append(lines, "  Use these tools to read actual source code before answering questions about the codebase.")
	}

	if s.cfg.ExamplesDir != "" && s.cfg.ExamplesDir != s.cfg.ProjectRoot {
		lines = append(lines,
			fmt.Sprintf("eino-examples directory: %s", s.cfg.ExamplesDir),
			"  When the user asks about examples or sample code, search here specifically:",
			fmt.Sprintf("  - grep(pattern=\"...\", path=\"%s\")", s.cfg.ExamplesDir),
			fmt.Sprintf("  - glob(pattern=\"%s/**/*.go\")", s.cfg.ExamplesDir),
		)
	}

	absWorkDir, err := filepath.Abs(filepath.Join(s.cfg.WorkspaceDir, sessionID))
	if err == nil {
		entries, _ := os.ReadDir(absWorkDir)
		var uploadedFiles []string
		for _, e := range entries {
			if !e.IsDir() {
				uploadedFiles = append(uploadedFiles, filepath.Join(absWorkDir, e.Name()))
			}
		}
		if len(uploadedFiles) > 0 {
			lines = append(lines,
				fmt.Sprintf("Session workspace: %s", absWorkDir),
				"  Uploaded files:",
			)
			for _, f := range uploadedFiles {
				lines = append(lines, "    - "+f)
			}
		}
	}

	ctx := strings.Join(lines, "\n")
	runMessages := make([]M, 0, len(history)+1)
	runMessages = append(runMessages, msgops.NewUser[M](ctx))
	runMessages = append(runMessages, msgops.NormalizeMessagesForModelInput(history)...)
	return runMessages
}

// handleUpload 处理文件上传到会话工作区。
func (s *Server[M]) handleUpload(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")

	absWorkDir, err := filepath.Abs(filepath.Join(s.cfg.WorkspaceDir, id))
	if err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := os.MkdirAll(absWorkDir, 0o755); err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(consts.StatusBadRequest, map[string]string{"error": "file field is required"})
		return
	}

	dst := filepath.Join(absWorkDir, filepath.Base(fileHeader.Filename))
	if err := c.SaveUploadedFile(fileHeader, dst); err != nil {
		c.JSON(consts.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	c.JSON(consts.StatusOK, map[string]string{
		"name": fileHeader.Filename,
		"path": dst,
	})
}

// sseLineWriter 实现 io.Writer 接口，缓冲数据直到遇到换行符。
// 每个完整的行以 SSE 事件方式发布（不含尾随换行符）。
type sseLineWriter struct {
	stream *sse.Stream
	buf    []byte
}

func (w *sseLineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		idx := -1
		for i, b := range w.buf {
			if b == '\n' {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		line := w.buf[:idx]
		w.buf = w.buf[idx+1:]
		if len(line) == 0 {
			continue
		}
		if err := w.stream.Publish(&sse.Event{Data: line}); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}
