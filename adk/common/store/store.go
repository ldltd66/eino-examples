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

// 文件功能说明：
// 本文件提供了一个基于内存的检查点存储实现（InMemoryStore）。
// 检查点（CheckPoint）存储用于保存代理对话的执行状态，
// 支持通过检查点 ID（CheckpointID）恢复到之前的对话状态，
// 从而实现在会话之间保存和恢复上下文的功能。
//
// 主要功能：
// 1. 实现 compose.CheckPointStore 接口
// 2. 提供 Set 方法：按 key 存储状态数据
// 3. 提供 Get 方法：按 key 读取状态数据
//
// 特性说明：
// - 数据保存在进程内存中，进程重启后数据丢失
// - 适用于单进程、临时状态的场景（如示例程序）
// - 生产环境应使用 Redis、数据库等持久化存储实现
//
// 依赖关系：
// - github.com/cloudwego/eino/compose: 组合构建工具（CheckPointStore 接口定义）

package store

import (
	"context"

	"github.com/cloudwego/eino/compose"
)

// NewInMemoryStore 创建一个新的基于内存的检查点存储实例。
//
// 功能说明：
// 初始化一个 inMemoryStore 实例，内部使用 map 存储检查点数据。
//
// 参数：
//   - 无
//
// 返回值：
//   - compose.CheckPointStore: 实现 CheckPointStore 接口的内存存储实例
func NewInMemoryStore() compose.CheckPointStore {
	// 创建并返回内存存储实例
	return &inMemoryStore{
		mem: map[string][]byte{}, // 初始化空的数据存储 map
	}
}

// inMemoryStore 是基于内存的检查点存储实现。
// 使用简单的 map[string][]byte 存储检查点数据。
type inMemoryStore struct {
	mem map[string][]byte // key: 检查点 ID；value: 检查点数据（序列化后的状态）
}

// Set 存储一个检查点数据到内存中。
//
// 功能说明：
// 将指定 key 对应的检查点数据保存到内存 map 中。
//
// 参数：
//   - ctx: 上下文（本实现未使用，保留以符合接口规范）
//   - key: 检查点唯一标识符
//   - value: 检查点数据内容
//
// 返回值：
//   - error: 错误信息（本实现始终返回 nil，因为内存存储不会失败）
func (i *inMemoryStore) Set(ctx context.Context, key string, value []byte) error {
	// 将数据存储到内存 map 中（键已存在时覆盖）
	i.mem[key] = value
	return nil
}

// Get 从内存中读取一个检查点数据。
//
// 功能说明：
// 根据 key 从内存 map 中查找检查点数据。
// 如果 key 不存在，返回 ok 为 false。
//
// 参数：
//   - ctx: 上下文（本实现未使用，保留以符合接口规范）
//   - key: 检查点唯一标识符
//
// 返回值：
//   - []byte: 找到的检查点数据（key 不存在时返回 nil）
//   - bool: 是否找到了对应的检查点
//   - error: 错误信息（本实现始终返回 nil）
func (i *inMemoryStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	// 从内存 map 中查找数据
	v, ok := i.mem[key]
	return v, ok, nil
}
