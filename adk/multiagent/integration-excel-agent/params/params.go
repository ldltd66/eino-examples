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
// 本文件提供基于 context.Context 的类型安全参数管理工具：
// - InitContextParams：在 context 中创建一个 sync.Map 用于存储业务参数；
// - AppendContextParams：向该 sync.Map 批量写入键值对；
// - GetTypedContextParams[T]：读取指定键并尝试断言为泛型类型 T；
// - MustGetContextParams[T]：读取并断言，失败时打印日志并返回零值。
//
// 该机制用于在代理链路中传递工作目录、任务 ID 等上下文信息，
// 而无需修改函数签名，避免参数逐层传递。
package params

import (
	"context"
	"log"
	"sync"
)

// customBizKey 是 context 中存储 sync.Map 的键
const customBizKey = "biz"

// InitContextParams 在 context 中初始化一个 sync.Map 用于存储业务参数。
func InitContextParams(ctx context.Context) context.Context {
	return context.WithValue(ctx, customBizKey, &sync.Map{}) // nolint
}

// AppendContextParams 将键值对批量写入 context 中的 sync.Map。
func AppendContextParams(ctx context.Context, values map[string]interface{}) {
	params, ok := ctx.Value(customBizKey).(*sync.Map)
	if !ok {
		log.Printf("[params.AppendContextParams] Failed to get params from context")
		return
	}

	for k, v := range values {
		params.Store(k, v)
	}
}

// GetTypedContextParams 从 context 中读取指定键并断言为类型 T。
// 若键不存在或类型不匹配则返回零值与 false。
func GetTypedContextParams[T any](ctx context.Context, mapKey string) (T, bool) {
	var empty T
	value, ok := getContextParams(ctx, mapKey)
	if !ok {
		return empty, false
	}
	valueT, ok := value.(T)
	if !ok {
		return empty, false
	}
	return valueT, true
}

// MustGetContextParams 从 context 中读取并断言为类型 T。
// 若键不存在或类型不匹配则打印日志并返回零值（不 panic）。
func MustGetContextParams[T any](ctx context.Context, mapKey string) T {
	var empty T
	value, ok := getContextParams(ctx, mapKey)
	if !ok {
		log.Printf("[params.MustGetContextParams] cannot get key: %v", mapKey)
		return empty
	}
	valueT, ok := value.(T)
	if !ok {
		log.Printf("[params.MustGetContextParams] value not string, key: %v", mapKey)
		return empty
	}
	return valueT
}

// getContextParams 从 context 中取出 sync.Map 并 Load 指定键。
func getContextParams(ctx context.Context, mapKey string) (interface{}, bool) {
	params, ok := ctx.Value(customBizKey).(*sync.Map)
	if !ok {
		log.Printf("[params.GetContextParams] Failed to get params from context")
		return nil, false
	}

	return params.Load(mapKey)
}
