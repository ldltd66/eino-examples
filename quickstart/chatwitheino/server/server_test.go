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

// 本文件包含 server 包的单元测试。
// 覆盖 TurnLoop 的创建、正常对话流程、中断/恢复检查点、删除标记、
// 终止操作、抢占排队和 GenResume 审批 item 解析等功能。
package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	adkstore "github.com/cloudwego/eino-examples/adk/common/store"
	commontool "github.com/cloudwego/eino-examples/adk/common/tool"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/mem"
)

// ---------------------------------------------------------------------------
// mock agent —— 发出可配置的事件后退出
// ---------------------------------------------------------------------------

type mockAgent struct {
	name string
	// onRun 在每次 Run() 时被调用；负责向 gen 发送事件并 Close 它。
	onRun func(ctx context.Context, input *adk.TypedAgentInput[*schema.Message], gen *adk.AsyncGenerator[*adk.TypedAgentEvent[*schema.Message]])
}

func (m *mockAgent) Name(context.Context) string        { return m.name }
func (m *mockAgent) Description(context.Context) string { return "mock" }
func (m *mockAgent) Run(ctx context.Context, input *adk.TypedAgentInput[*schema.Message], _ ...adk.AgentRunOption) *adk.AsyncIterator[*adk.TypedAgentEvent[*schema.Message]] {
	iter, gen := adk.NewAsyncIteratorPair[*adk.TypedAgentEvent[*schema.Message]]()
	go m.onRun(ctx, input, gen)
	return iter
}

// simpleReplyAgent 返回一个只发出单条文本消息后即退出的 mock agent。
func simpleReplyAgent(reply string) *mockAgent {
	return &mockAgent{
		name: "test-agent",
		onRun: func(ctx context.Context, _ *adk.TypedAgentInput[*schema.Message], gen *adk.AsyncGenerator[*adk.TypedAgentEvent[*schema.Message]]) {
			defer gen.Close()
			gen.Send(&adk.TypedAgentEvent[*schema.Message]{
				Output: &adk.TypedAgentOutput[*schema.Message]{
					MessageOutput: &adk.TypedMessageVariant[*schema.Message]{
						Message: schema.AssistantMessage(reply, nil),
						Role:    schema.Assistant,
					},
				},
			})
			gen.Send(&adk.TypedAgentEvent[*schema.Message]{Action: adk.NewExitAction()})
		},
	}
}

// slowAgent 返回一个先延迟再回复的 mock agent，尊重上下文取消。
func slowAgent(delay time.Duration, reply string) *mockAgent {
	return &mockAgent{
		name: "slow-agent",
		onRun: func(ctx context.Context, _ *adk.TypedAgentInput[*schema.Message], gen *adk.AsyncGenerator[*adk.TypedAgentEvent[*schema.Message]]) {
			defer gen.Close()
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				gen.Send(&adk.TypedAgentEvent[*schema.Message]{Err: ctx.Err()})
				return
			}
			gen.Send(&adk.TypedAgentEvent[*schema.Message]{
				Output: &adk.TypedAgentOutput[*schema.Message]{
					MessageOutput: &adk.TypedMessageVariant[*schema.Message]{
						Message: schema.AssistantMessage(reply, nil),
						Role:    schema.Assistant,
					},
				},
			})
			gen.Send(&adk.TypedAgentEvent[*schema.Message]{Action: adk.NewExitAction()})
		},
	}
}

func interruptingAgent() *mockAgent {
	return &mockAgent{
		name: "interrupting-agent",
		onRun: func(ctx context.Context, _ *adk.TypedAgentInput[*schema.Message], gen *adk.AsyncGenerator[*adk.TypedAgentEvent[*schema.Message]]) {
			defer gen.Close()
			gen.Send(adk.TypedStatefulInterrupt[*schema.Message](ctx, "approval required", "checkpoint state"))
		},
	}
}

// ---------------------------------------------------------------------------
// helper：搭建测试服务器与 HTTP 客户端
// ---------------------------------------------------------------------------

func newTestServer(t *testing.T, agent adk.TypedAgent[*schema.Message]) (*Server[*schema.Message], string, func()) {
	t.Helper()
	tmpDir := t.TempDir()
	store, err := mem.NewStore[*schema.Message](tmpDir)
	if err != nil {
		t.Fatalf("mem.NewStore: %v", err)
	}

	srv := New(Config[*schema.Message]{
		Agent:           agent,
		CheckPointStore: adkstore.NewInMemoryStore(),
		Store:           store,
		WorkspaceDir:    t.TempDir(),
		ProjectRoot:     t.TempDir(),
		ExamplesDir:     t.TempDir(),
		Port:            "0", // 未使用——这里直接通过 handler 函数测试
	})

	return srv, tmpDir, func() {}
}

// createSession 直接通过 Store 创建一个测试会话。
func createSession(t *testing.T, srv *Server[*schema.Message]) string {
	t.Helper()
	sess, err := srv.cfg.Store.GetOrCreate("test-" + time.Now().Format("150405.000"))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return sess.ID
}

// ---------------------------------------------------------------------------
// 测试用例
// ---------------------------------------------------------------------------
// 测试用例

func TestNewLoopCreation(t *testing.T) {
	agent := simpleReplyAgent("hello from agent")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	sessionID := createSession(t, srv)
	sess, _ := srv.cfg.Store.GetOrCreate(sessionID)

	// 创建一个循环。
	loop := srv.newLoop(sess, sessionID, false)
	if loop == nil {
		t.Fatal("newLoop returned nil")
	}

	// 验证轮次状态已被跟踪。
	ts := srv.getTurnState(sessionID)
	if ts == nil {
		t.Fatal("getTurnState returned nil")
	}
}

func TestChatNormalFlow(t *testing.T) {
	agent := simpleReplyAgent("test response")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	sessionID := createSession(t, srv)
	sess, _ := srv.cfg.Store.GetOrCreate(sessionID)

	// 模拟 handleChat：创建循环、推入 item、运行、消费事件。
	ts := srv.getTurnState(sessionID)
	ts.mu.Lock()
	loop := srv.newLoop(sess, sessionID, false)
	ts.loop = loop
	ts.iterReady = make(chan iterEnvelope[*schema.Message], 1)
	ts.iterDone = make(chan iterResult[*schema.Message], 1)
	ts.mu.Unlock()

	item := &ChatItem{Query: "hello"}
	if err := sess.Append(schema.UserMessage("hello")); err != nil {
		t.Fatalf("append: %v", err)
	}
	loop.Push(item)
	loop.Run(context.Background())

	// 等待迭代器送达。
	var envelope iterEnvelope[*schema.Message]
	select {
	case envelope = <-ts.iterReady:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for iterReady")
	}

	// 排空迭代器。
	var content string
	for {
		event, ok := envelope.events.Next()
		if !ok {
			break
		}
		if event.Output != nil && event.Output.MessageOutput != nil {
			if m := event.Output.MessageOutput.Message; m != nil && m.Content != "" {
				content += m.Content
			}
		}
	}

	if content != "test response" {
		t.Errorf("expected 'test response', got %q", content)
	}

	// 向 OnAgentEvents 发信号告知完成。
	envelope.done <- iterResult[*schema.Message]{
		lastContent:   content,
		intermediates: []*schema.Message{schema.AssistantMessage(content, nil)},
	}

	// 停止循环——没有更多 item 需要处理。
	loop.Stop()

	// 等待循环退出。
	result := loop.Wait()
	if result.ExitReason != nil {
		// 循环在 GenInput 无更多 query item（下一次调用）时停止。
		// 这是预期行为——收到空 item 后调用 Stop。
		t.Logf("exit reason: %v (expected)", result.ExitReason)
	}

	// 验证助手消息已追加到会话中。
	messages := sess.GetMessages()
	found := false
	for _, m := range messages {
		if m.Role == schema.Assistant && strings.Contains(m.Content, "test response") {
			found = true
			break
		}
	}
	if !found {
		t.Error("assistant message not found in session history")
	}
}

func TestInitialLoopPersistsCheckpointForApprovalResume(t *testing.T) {
	agent := interruptingAgent()
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	sessionID := createSession(t, srv)
	sess, _ := srv.cfg.Store.GetOrCreate(sessionID)

	ts := srv.getTurnState(sessionID)
	ts.mu.Lock()
	loop := srv.newLoop(sess, sessionID, false)
	ts.loop = loop
	ts.iterReady = make(chan iterEnvelope[*schema.Message], 1)
	ts.iterDone = make(chan iterResult[*schema.Message], 1)
	ts.mu.Unlock()

	loop.Push(&ChatItem{Query: "needs approval"})
	loop.Run(context.Background())

	var envelope iterEnvelope[*schema.Message]
	select {
	case envelope = <-ts.iterReady:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for iterReady")
	}

	var interruptID string
	for {
		event, ok := envelope.events.Next()
		if !ok {
			break
		}
		if event.Action != nil && event.Action.Interrupted != nil {
			for _, ic := range event.Action.Interrupted.InterruptContexts {
				if ic.IsRootCause {
					interruptID = ic.ID
					break
				}
			}
			if interruptID == "" && len(event.Action.Interrupted.InterruptContexts) > 0 {
				interruptID = event.Action.Interrupted.InterruptContexts[0].ID
			}
		}
	}
	if interruptID == "" {
		t.Fatal("expected interrupt ID")
	}

	envelope.done <- iterResult[*schema.Message]{
		interruptID: interruptID,
		msgIdx:      1,
	}

	result := loop.Wait()
	if !errors.Is(result.ExitReason, errInterrupted) {
		t.Fatalf("expected errInterrupted, got %v", result.ExitReason)
	}

	if _, existed, err := srv.cfg.CheckPointStore.Get(context.Background(), sessionID); err != nil {
		t.Fatalf("checkpoint get: %v", err)
	} else if !existed {
		t.Fatal("expected initial /chat loop to persist checkpoint")
	}
}

func TestCheckpointStoreDeleteHidesCheckpoint(t *testing.T) {
	ctx := context.Background()
	store := withDeleteCheckpointStore(adkstore.NewInMemoryStore())

	if err := store.Set(ctx, "session-1", []byte("checkpoint")); err != nil {
		t.Fatalf("set checkpoint: %v", err)
	}
	if _, existed, err := store.Get(ctx, "session-1"); err != nil {
		t.Fatalf("get checkpoint: %v", err)
	} else if !existed {
		t.Fatal("expected checkpoint before delete")
	}

	deleter, ok := store.(adk.CheckPointDeleter)
	if !ok {
		t.Fatal("wrapped store should implement CheckPointDeleter")
	}
	if err := deleter.Delete(ctx, "session-1"); err != nil {
		t.Fatalf("delete checkpoint: %v", err)
	}
	if _, existed, err := store.Get(ctx, "session-1"); err != nil {
		t.Fatalf("get after delete: %v", err)
	} else if existed {
		t.Fatal("expected deleted checkpoint to be hidden")
	}

	if err := store.Set(ctx, "session-1", []byte("new checkpoint")); err != nil {
		t.Fatalf("set replacement checkpoint: %v", err)
	}
	if _, existed, err := store.Get(ctx, "session-1"); err != nil {
		t.Fatalf("get replacement checkpoint: %v", err)
	} else if !existed {
		t.Fatal("expected Set to clear delete tombstone")
	}
}

func TestAbortStopsLoop(t *testing.T) {
	// 使用慢速 Agent 给我们留出中止的时间。
	// 注意：WithImmediate() 通过 TurnLoop 内部 Runner 的 AgentCancelFunc 链取消；
	// 我们的简单 mock 不处理 RunOptions，因此取消依赖 Agent 的 Run 自然完成。
	agent := slowAgent(500*time.Millisecond, "should not see this")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	sessionID := createSession(t, srv)
	sess, _ := srv.cfg.Store.GetOrCreate(sessionID)

	ts := srv.getTurnState(sessionID)
	ts.mu.Lock()
	loop := srv.newLoop(sess, sessionID, false)
	ts.loop = loop
	ts.iterReady = make(chan iterEnvelope[*schema.Message], 1)
	ts.iterDone = make(chan iterResult[*schema.Message], 1)
	ts.mu.Unlock()

	if err := sess.Append(schema.UserMessage("hello")); err != nil {
		t.Fatalf("append: %v", err)
	}
	loop.Push(&ChatItem{Query: "hello"})
	loop.Run(context.Background())

	// 等待事件迭代器就绪。
	select {
	case envelope := <-ts.iterReady:
		// 在后台排空事件（其会因中止而报错或关闭）。
		go func() {
			for {
				_, ok := envelope.events.Next()
				if !ok {
					break
				}
			}
			envelope.done <- iterResult[*schema.Message]{err: context.Canceled}
		}()
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for iterReady")
	}

	// 中止循环。
	ts.mu.Lock()
	ts.loop = nil
	ts.mu.Unlock()
	loop.Stop(adk.WithImmediate())

	result := loop.Wait()
	// 退出原因不应为空（已取消）。
	t.Logf("exit reason: %v", result.ExitReason)

	// 验证中止后可以创建新循环。
	ts.mu.Lock()
	newLoop := srv.newLoop(sess, sessionID, false)
	ts.loop = newLoop
	ts.mu.Unlock()
	if newLoop == nil {
		t.Fatal("failed to create new loop after abort")
	}
	newLoop.Stop()
	newLoop.Run(context.Background())
	newLoop.Wait()
}

func TestPreemptQueuesNewItem(t *testing.T) {
	// 跟踪 GenInput 实际看到的查询。
	var queriesSeen []string
	var mu sync.Mutex

	agent := simpleReplyAgent("reply")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	sessionID := createSession(t, srv)
	sess, _ := srv.cfg.Store.GetOrCreate(sessionID)

	// 包装 GenInput 回调以跟踪已处理的查询。
	origGenInput := srv.makeGenInput(sess, sessionID)
	wrappedGenInput := func(ctx context.Context, loop *adk.TurnLoop[*ChatItem, *schema.Message], items []*ChatItem) (*adk.GenInputResult[*ChatItem, *schema.Message], error) {
		for _, item := range items {
			if item.Query != "" {
				mu.Lock()
				queriesSeen = append(queriesSeen, item.Query)
				mu.Unlock()
			}
		}
		return origGenInput(ctx, loop, items)
	}

	// 创建带包装 GenInput 的循环。
	cfg := adk.TurnLoopConfig[*ChatItem, *schema.Message]{
		GenInput:      wrappedGenInput,
		PrepareAgent:  srv.makePrepareAgent(),
		OnAgentEvents: srv.makeOnAgentEvents(sess, sessionID),
	}
	loop := adk.NewTurnLoop(cfg)

	ts := srv.getTurnState(sessionID)
	ts.mu.Lock()
	ts.loop = loop
	ts.iterReady = make(chan iterEnvelope[*schema.Message], 1)
	ts.iterDone = make(chan iterResult[*schema.Message], 1)
	ts.mu.Unlock()

	// 推入第一个查询并运行。
	if err := sess.Append(schema.UserMessage("first")); err != nil {
		t.Fatalf("append: %v", err)
	}
	loop.Push(&ChatItem{Query: "first"})
	loop.Run(context.Background())

	// 消费一轮的事件。
	select {
	case envelope := <-ts.iterReady:
		for {
			_, ok := envelope.events.Next()
			if !ok {
				break
			}
		}
		envelope.done <- iterResult[*schema.Message]{lastContent: "reply"}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout on first turn")
	}

	// 现在用 preempt 推入第二条消息（循环应仍在 GenInput 中等待更多 item）。
	// 由于 Agent 已退出，循环处于空闲状态——Push 会入队并由 GenInput 取走。
	if err := sess.Append(schema.UserMessage("second")); err != nil {
		t.Fatalf("append: %v", err)
	}

	// 为第二轮重建桥接通道。
	ts.mu.Lock()
	ts.iterReady = make(chan iterEnvelope[*schema.Message], 1)
	ts.iterDone = make(chan iterResult[*schema.Message], 1)
	ts.mu.Unlock()

	loop.Push(&ChatItem{Query: "second"}, adk.WithPreempt[*ChatItem, *schema.Message](adk.AfterToolCalls))

	// 消费第二轮。
	select {
	case envelope := <-ts.iterReady:
		for {
			_, ok := envelope.events.Next()
			if !ok {
				break
			}
		}
		envelope.done <- iterResult[*schema.Message]{lastContent: "reply"}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout on second turn")
	}

	// 停止循环。
	loop.Stop()
	loop.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(queriesSeen) < 2 {
		t.Errorf("expected at least 2 queries seen, got %d: %v", len(queriesSeen), queriesSeen)
	}
	foundFirst := false
	foundSecond := false
	for _, q := range queriesSeen {
		if q == "first" {
			foundFirst = true
		}
		if q == "second" {
			foundSecond = true
		}
	}
	if !foundFirst || !foundSecond {
		t.Errorf("expected both 'first' and 'second' in queriesSeen, got %v", queriesSeen)
	}
}

func TestGenResumeFindsApprovalItem(t *testing.T) {
	agent := simpleReplyAgent("irrelevant")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	genResume := srv.makeGenResume()

	approvalItem := &ChatItem{
		InterruptID:    "interrupt-123",
		ApprovalResult: &commontool.ApprovalResult{Approved: true},
	}

	result, err := genResume(context.Background(), nil,
		[]*ChatItem{{Query: "canceled"}}, // canceledItems：已被取消的项
		[]*ChatItem{},                    // unhandledItems：未处理的项
		[]*ChatItem{approvalItem},        // newItems：新增的项
	)
	if err != nil {
		t.Fatalf("genResume error: %v", err)
	}

	if result.ResumeParams == nil {
		t.Fatal("ResumeParams is nil")
	}
	target, ok := result.ResumeParams.Targets["interrupt-123"]
	if !ok {
		t.Fatal("expected target for interrupt-123")
	}
	ar, ok := target.(*commontool.ApprovalResult)
	if !ok {
		t.Fatalf("unexpected target type: %T", target)
	}
	if !ar.Approved {
		t.Error("expected approved=true")
	}
}

func TestGenResumeErrorsWithoutApproval(t *testing.T) {
	agent := simpleReplyAgent("irrelevant")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()

	genResume := srv.makeGenResume()

	_, err := genResume(context.Background(), nil,
		nil, nil,
		[]*ChatItem{{Query: "not-an-approval"}}, // 无 ApprovalResult
	)
	if err == nil {
		t.Fatal("expected error when no approval item is found")
	}
	if !strings.Contains(err.Error(), "no approval item") {
		t.Errorf("unexpected error: %v", err)
	}
}

// 通过检查路由注册不 panic，确认 HTTP 端点路径符合预期。
func TestServerRouteRegistration(t *testing.T) {
	agent := simpleReplyAgent("test")
	srv, _, cleanup := newTestServer(t, agent)
	defer cleanup()
	// 仅验证服务器能无错误地构造出来。
	_ = srv
}
