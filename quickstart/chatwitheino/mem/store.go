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

// 本文件提供了基于 JSONL 文件的会话持久化存储实现。
// 每个会话保存为一个同名的 .jsonl 文件，首行为包含元信息的表头，
// 后续每行为一条消息记录。支持会话的创建、加载、追加、删除和列表查询。
package mem

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
)

// SessionMeta 提供会话列表所需的摘要信息（ID、标题、创建时间）。
type SessionMeta struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}

// Session 保存单个会话的内存状态（消息列表、待审批中断 ID、A2UI 槽位索引）。
type Session[M adk.MessageType] struct {
	ID        string
	CreatedAt time.Time

	filePath           string
	mu                 sync.Mutex
	messages           []M
	pendingInterruptID string // Agent 暂停等待人工审批期间非空
	msgIdx             int    // 上次中断时点对应的 A2UI 组件槽位索引
}

// SetPendingInterruptID 保存中断 ID，供审批接口后续恢复该中断时使用。
func (s *Session[M]) SetPendingInterruptID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingInterruptID = id
}

// GetPendingInterruptID 返回待处理的中断 ID，没有则为空字符串。
func (s *Session[M]) GetPendingInterruptID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingInterruptID
}

// SetMsgIdx 记录 A2UI 组件槽位计数器，使恢复对话时能续接渲染位置。
func (s *Session[M]) SetMsgIdx(idx int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgIdx = idx
}

// GetMsgIdx 返回已存储的组件槽位计数器。
func (s *Session[M]) GetMsgIdx() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.msgIdx
}

// Append 把一条消息加入内存并持久化到磁盘。
// 存储前会先用 NormalizeForSession 进行会话规范化（如合并流式推理块）。
func (s *Session[M]) Append(msg M) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	msg = msgops.NormalizeForSession(msg)
	s.messages = append(s.messages, msg)

	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(s.filePath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = fmt.Fprintf(f, "%s\n", data)
	return err
}

// GetMessages 返回全部消息的快照（副本）。
func (s *Session[M]) GetMessages() []M {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]M, len(s.messages))
	copy(result, s.messages)
	return result
}

// Title 从第一条用户消息推导会话展示标题（超长截断为 60 字符）。
func (s *Session[M]) Title() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, msg := range s.messages {
		if text := msgops.UserText(msg); text != "" {
			title := text
			if len([]rune(title)) > 60 {
				title = string([]rune(title)[:60]) + "..."
			}
			return title
		}
	}
	return "New Session"
}

// Store 管理由 JSONL 文件持久化的会话。
//
// 文件格式：
//
//	{"type":"session","id":"...","created_at":"...","message_kind":"agentic"}   ← 表头（第 1 行）
//	{"role":"user","content_blocks":[...]}                                      ← 消息记录（第 2 行起）
type Store[M adk.MessageType] struct {
	dir   string
	kind  msgops.Kind
	mu    sync.Mutex
	cache map[string]*Session[M]
}

// NewStore 创建基于指定目录（不存在则创建）的会话存储。
func NewStore[M adk.MessageType](dir string) (*Store[M], error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create session dir: %w", err)
	}
	return &Store[M]{
		dir:   dir,
		kind:  msgops.KindOf[M](),
		cache: make(map[string]*Session[M]),
	}, nil
}

// GetOrCreate 返回指定会话，不存在时自动创建。
func (s *Store[M]) GetOrCreate(id string) (*Session[M], error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sess, ok := s.cache[id]; ok {
		return sess, nil
	}

	filePath := filepath.Join(s.dir, id+".jsonl")

	var (
		sess *Session[M]
		err  error
	)
	if _, statErr := os.Stat(filePath); os.IsNotExist(statErr) {
		sess, err = createSession[M](id, filePath)
	} else {
		sess, err = loadSession[M](filePath)
	}
	if err != nil {
		return nil, err
	}

	s.cache[id] = sess
	return sess, nil
}

// List 返回所有已知会话的元信息列表（用于会话列表页）。
func (s *Store[M]) List() ([]SessionMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}

	var metas []SessionMeta
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".jsonl")

		if sess, ok := s.cache[id]; ok {
			metas = append(metas, SessionMeta{ID: id, Title: sess.Title(), CreatedAt: sess.CreatedAt})
			continue
		}

		sess, loadErr := loadSession[M](filepath.Join(s.dir, e.Name()))
		if loadErr != nil {
			continue
		}
		metas = append(metas, SessionMeta{ID: id, Title: sess.Title(), CreatedAt: sess.CreatedAt})
	}
	return metas, nil
}

// Delete 删除会话文件并从缓存中移除。
func (s *Store[M]) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	filePath := filepath.Join(s.dir, id+".jsonl")
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(s.cache, id)
	return nil
}

// sessionHeader 是每个会话文件的第一行 JSONL 记录。
type sessionHeader struct {
	Type        string      `json:"type"`
	ID          string      `json:"id"`
	CreatedAt   time.Time   `json:"created_at"`
	MessageKind msgops.Kind `json:"message_kind,omitempty"`
}

// createSession 创建一个新的会话文件并初始化 Session 对象。
func createSession[M adk.MessageType](id, filePath string) (*Session[M], error) {
	header := sessionHeader{
		Type:        "session",
		ID:          id,
		CreatedAt:   time.Now().UTC(),
		MessageKind: msgops.KindOf[M](),
	}
	data, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filePath, append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	return &Session[M]{
		ID:        id,
		CreatedAt: header.CreatedAt,
		filePath:  filePath,
		messages:  make([]M, 0),
	}, nil
}

// loadSession 从 JSONL 文件加载会话数据，解析首行表头和后续消息记录。
// 消息类型不匹配时会报错；对格式错误的消息行则跳过不处理。
func loadSession[M adk.MessageType](filePath string) (*Session[M], error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)

	// 第一行：头部
	if !scanner.Scan() {
		return nil, fmt.Errorf("empty session file: %s", filePath)
	}
	var header sessionHeader
	if err := json.Unmarshal(scanner.Bytes(), &header); err != nil {
		return nil, fmt.Errorf("bad session header in %s: %w", filePath, err)
	}
	if err := msgops.ValidateKind(header.MessageKind, msgops.KindOf[M](), true); err != nil {
		return nil, fmt.Errorf("cannot load session %s: %w", filePath, err)
	}

	sess := &Session[M]{
		ID:        header.ID,
		CreatedAt: header.CreatedAt,
		filePath:  filePath,
		messages:  make([]M, 0),
	}

	// 其余行：消息
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		msg, err := msgops.UnmarshalMessage[M]([]byte(line))
		if err != nil {
			continue // 跳过格式错误的行
		}
		sess.messages = append(sess.messages, msgops.NormalizeForSession(msg))
	}

	return sess, scanner.Err()
}
