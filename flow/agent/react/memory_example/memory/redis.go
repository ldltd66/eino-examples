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

	miniredis "github.com/alicebob/miniredis/v2"
	"github.com/cloudwego/eino/schema"
	"github.com/redis/go-redis/v9"
)

// RedisStore persists serialized messages in Redis under the provided session key.
// RedisStore 是 MemoryStore 的 Redis 实现，将会话消息序列化后存储在 Redis 中。
// 由于 Redis 天然支持多进程/多实例共享，适合在生产环境的多节点部署中使用。
type RedisStore struct {
	cli *redis.Client // Redis 客户端
}

// NewRedisStore 根据给定的 Redis 客户端创建一个 RedisStore 实例。
// 参数:
//   - cli: 已配置好的 Redis 客户端
//
// 返回值: RedisStore 实例
func NewRedisStore(cli *redis.Client) *RedisStore {
	return &RedisStore{cli: cli}
}

// Write encodes and stores messages using Redis SET.
// Write 将消息序列化后写入 Redis，key 为会话 ID。
// 参数:
//   - ctx: 上下文
//   - sessionID: 会话 ID，作为 Redis 的 key
//   - msgs: 要保存的消息列表
//
// 返回值: error 写入失败时返回错误
func (s *RedisStore) Write(ctx context.Context, sessionID string, msgs []*schema.Message) error {
	// 先使用 Gob 序列化消息
	b, err := EncodeMessages(msgs)
	if err != nil {
		return err
	}
	// SET 命令存储，第二个参数 0 表示不设置过期时间
	return s.cli.Set(ctx, sessionID, b, 0).Err()
}

// Read returns decoded messages from Redis GET; returns nil if not found.
// Read 从 Redis 读取并反序列化某会话的历史消息。
// 参数:
//   - ctx: 上下文
//   - sessionID: 会话 ID
//
// 返回值:
//   - []*schema.Message: 恢复的消息列表，会话不存在时返回 nil
//   - error: 读取或解码失败时返回错误
func (s *RedisStore) Read(ctx context.Context, sessionID string) ([]*schema.Message, error) {
	res, err := s.cli.Get(ctx, sessionID).Bytes()
	// 会话不存在（key 不存在）时返回空结果而非错误
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return DecodeMessages(res)
}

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
func (s *RedisStore) Query(ctx context.Context, sessionID, text string, limit int) ([]*schema.Message, error) {
	msgs, err := s.Read(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 || text == "" {
		return nil, nil
	}
	out := make([]*schema.Message, 0, limit)
	// 将检索词统一转为小写，实现不区分大小写的匹配
	q := strings.ToLower(text)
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

// NewMiniRedisClient starts an embedded Redis server for local demos/tests.
// NewMiniRedisClient 启动一个嵌入式 Redis 服务（miniredis），用于本地演示和测试，
// 无需安装真实的 Redis 服务端。
// 返回值:
//   - *redis.Client: 连接嵌入式 Redis 的客户端
//   - func(): 关闭函数，调用后释放资源
//   - error: 启动失败时返回错误
func NewMiniRedisClient() (*redis.Client, func(), error) {
	// 启动嵌入式 Redis 服务
	srv, err := miniredis.Run()
	if err != nil {
		return nil, nil, err
	}
	cli := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	closer := func() { srv.Close() } // 关闭函数
	return cli, closer, nil
}
