/*
 * Copyright 2025 CloudWeGo Authors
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

package memory

import (
	"context"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

// InMemoryStore keeps serialized messages in a process-local map.
// Suitable for demos/tests; not shared across processes.
// InMemoryStore 是 MemoryStore 的内存实现，将序列化后的消息保存在进程本地 map 中。
// 适用于演示和测试场景；由于数据只存在于当前进程内存中，无法跨进程共享，
// 程序重启后数据即丢失。
type InMemoryStore struct {
	mu   sync.RWMutex      // 读写锁，保证并发安全
	data map[string][]byte // sessionID => 序列化后的消息数据
}

// NewInMemoryStore 创建一个空的 InMemoryStore 实例。
// 返回值: 初始化好的存储实例
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{data: make(map[string][]byte)}
}

// Write encodes and stores messages for the given key.
// Write 将消息序列化并保存到内存 map 中。
// 参数:
//   - ctx: 上下文
//   - sessionID: 会话 ID，作为 map 的 key
//   - msgs: 要保存的消息列表
//
// 返回值: error 序列化失败时返回错误
func (s *InMemoryStore) Write(ctx context.Context, sessionID string, msgs []*schema.Message) error {
	// 先使用 Gob 序列化消息
	b, err := EncodeMessages(msgs)
	if err != nil {
		return err
	}
	// 加写锁后写入 map
	s.mu.Lock()
	s.data[sessionID] = b
	s.mu.Unlock()
	return nil
}

// Read returns decoded messages for the given session; returns nil if absent.
// Read 读取并反序列化某个会话的消息。
// 参数:
//   - ctx: 上下文
//   - sessionID: 会话 ID
//
// 返回值:
//   - []*schema.Message: 恢复的消息列表，会话不存在时返回 nil
//   - error: 解码失败时返回错误
func (s *InMemoryStore) Read(ctx context.Context, sessionID string) ([]*schema.Message, error) {
	// 加读锁读取序列化数据
	s.mu.RLock()
	b := s.data[sessionID]
	s.mu.RUnlock()
	return DecodeMessages(b)
}

// Query performs a simple substring search on message contents for the session.
// Query 在会话历史中检索包含指定文本的消息（不区分大小写的子串匹配）。
// 参数:
//   - ctx: 上下文
//   - sessionID: 会话 ID
//   - text: 检索关键词
//   - limit: 返回结果数量上限（<=0 表示不限）
//
// 返回值:
//   - []*schema.Message: 匹配的消息列表
//   - error: 读取失败时返回错误
func (s *InMemoryStore) Query(ctx context.Context, sessionID, text string, limit int) ([]*schema.Message, error) {
	msgs, err := s.Read(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	// 无历史或空关键词时直接返回空结果
	if len(msgs) == 0 || text == "" {
		return nil, nil
	}
	// 将检索词统一转为小写，实现不区分大小写的匹配
	q := strings.ToLower(text)
	out := make([]*schema.Message, 0, limit)
	for _, m := range msgs {
		if m == nil {
			continue
		}
		if strings.Contains(strings.ToLower(m.Content), q) {
			out = append(out, m)
			// 达到数量上限后提前结束
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
