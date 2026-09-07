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

// 本文件实现了 BatchNode 内部使用的 checkpoint 存储。
// 该存储将每个子任务的 checkpoint 数据按索引隔离，
// 确保不同子任务之间的状态互不干扰。
//
// 注意：此存储仅供 BatchNode 内部使用，不用于外部的中断/恢复机制。
// BatchNode 的中断状态通过 CompositeInterrupt 机制持久化，
// 而不是通过此 checkpoint store。
package batch

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// batchBridgeStore 实现了 compose.CheckPointStore 接口，
// 按批量索引（batch index）存储 checkpoint 数据。
// 每个子任务拥有独立的 checkpoint 命名空间。
type batchBridgeStore struct {
	mu   sync.RWMutex   // 读写锁，保证并发安全
	data map[int][]byte // 索引 -> checkpoint 数据的映射
}

// newBatchBridgeStore 创建并返回一个新的空 checkpoint 存储。
func newBatchBridgeStore() *batchBridgeStore {
	return &batchBridgeStore{
		data: make(map[int][]byte),
	}
}

// makeBatchCheckpointID 根据批量索引生成 checkpoint ID。
// 格式为 "batch_0"、"batch_1" 等，用于区分不同子任务的 checkpoint。
//
// 参数：
//   - index：子任务的索引号
//
// 返回：格式化后的 checkpoint ID 字符串
func makeBatchCheckpointID(index int) string {
	return fmt.Sprintf("batch_%d", index)
}

// parseBatchIndex 从 checkpoint ID 中解析出批量索引。
// 如果 ID 格式无效（不以 "batch_" 开头），则返回错误。
//
// 参数：
//   - checkPointID：格式为 "batch_N" 的 checkpoint ID
//
// 返回：解析出的索引号和可能的错误
func parseBatchIndex(checkPointID string) (int, error) {
	if !strings.HasPrefix(checkPointID, "batch_") {
		return 0, fmt.Errorf("invalid batch checkpoint ID: %s", checkPointID)
	}
	indexStr := strings.TrimPrefix(checkPointID, "batch_")
	return strconv.Atoi(indexStr)
}

// Get 根据 checkpoint ID 获取对应的 checkpoint 数据。
// 实现 compose.CheckPointStore 接口。
//
// 参数：
//   - _：上下文（此实现不使用）
//   - checkPointID：格式为 "batch_N" 的 checkpoint ID
//
// 返回：checkpoint 数据、是否存在、以及可能的错误
func (m *batchBridgeStore) Get(_ context.Context, checkPointID string) ([]byte, bool, error) {
	index, err := parseBatchIndex(checkPointID)
	if err != nil {
		return nil, false, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	data, ok := m.data[index]
	return data, ok, nil
}

// Set 根据 checkpoint ID 存储 checkpoint 数据。
// 实现 compose.CheckPointStore 接口。
//
// 参数：
//   - _：上下文（此实现不使用）
//   - checkPointID：格式为 "batch_N" 的 checkpoint ID
//   - checkPoint：要存储的 checkpoint 数据
//
// 返回：可能的错误
func (m *batchBridgeStore) Set(_ context.Context, checkPointID string, checkPoint []byte) error {
	index, err := parseBatchIndex(checkPointID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.data[index] = checkPoint
	return nil
}
