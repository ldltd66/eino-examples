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

// Package memory 为 ReAct Agent 提供多轮对话历史的持久化存储能力。
//
// 核心抽象是 MemoryStore 接口，它定义了三个操作：
//   - Write: 将会话消息写入存储
//   - Read: 读取某个会话的历史消息
//   - Query: 按关键词检索历史消息
//
// 序列化使用 Go 标准库的 Gob 编码（详见 EncodeMessages / DecodeMessages）。
// 本包提供了两个实现：
//   - InMemoryStore（inmem.go）：进程内内存实现，适合演示和测试
//   - RedisStore（redis.go）：基于 Redis 的实现，适合多进程共享
package memory

import (
	"bytes"
	"context"
	"encoding/gob"

	"github.com/cloudwego/eino/schema"
)

// MemoryStore persists and restores short-term conversation history.
// Implementations are responsible for storing a slice of messages under a session key.
// MemoryStore 定义了多轮对话记忆的存储接口：
//   - Write: 将一组消息按会话 ID 存储
//   - Read: 按会话 ID 读取历史消息
//   - Query: 按关键词在会话历史中检索消息
type MemoryStore interface {
	Write(ctx context.Context, sessionID string, msgs []*schema.Message) error
	Read(ctx context.Context, sessionID string) ([]*schema.Message, error)
	Query(ctx context.Context, sessionID, text string, limit int) ([]*schema.Message, error)
}

// Gob registrations for eino message types are provided by the framework; no manual registration needed here.
// eino 的 message 类型的 Gob 注册由框架自身完成，这里无需手动注册。

// EncodeMessages serializes messages using Gob.
// EncodeMessages 使用 Gob 将一组消息序列化为字节切片。
// 参数:
//   - msgs: 要序列化的消息列表
//
// 返回值:
//   - []byte: 序列化后的字节数据
//   - error: 序列化失败时返回错误
func EncodeMessages(msgs []*schema.Message) ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(msgs); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodeMessages deserializes messages previously encoded by EncodeMessages.
// DecodeMessages 将 EncodeMessages 产生的字节数据反序列化回消息列表。
// 参数:
//   - b: 编码后的字节数据
//
// 返回值:
//   - []*schema.Message: 反序列化得到的消息列表
//   - error: 反序列化失败时返回错误
func DecodeMessages(b []byte) ([]*schema.Message, error) {
	// 空数据直接返回 nil，避免解码错误
	if len(b) == 0 {
		return nil, nil
	}
	dec := gob.NewDecoder(bytes.NewReader(b))
	var msgs []*schema.Message
	if err := dec.Decode(&msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}
