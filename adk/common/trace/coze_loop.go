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
// 本文件提供了 CozeLoop（cozeloop）链路追踪的集成工具函数。
// CozeLoop 是一个 LLM 应用的可观测性平台（https://loop.coze.cn），
// 可以追踪代理的执行过程、记录输入输出、查看调用链路。
//
// 主要功能：
// 1. 根据环境变量配置（COZELOOP_WORKSPACE_ID 和 COZELOOP_API_TOKEN）
//    判断是否启用 CozeLoop 追踪
// 2. 初始化 CozeLoop 客户端并注册全局回调处理器
// 3. 提供 StartSpan / EndSpan 辅助函数，用于记录自定义追踪区间
//
// 启用条件：
// 同时设置了以下两个环境变量才会启用：
// - COZELOOP_WORKSPACE_ID: CozeLoop 工作空间 ID
// - COZELOOP_API_TOKEN: CozeLoop API 令牌
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/callbacks/cozeloop: eino 的 CozeLoop 回调适配
// - github.com/cloudwego/eino/callbacks: eino 回调机制
// - github.com/coze-dev/cozeloop-go: CozeLoop 官方 Go SDK

package trace

import (
	"context"
	"log"
	"os"

	ccb "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/coze-dev/cozeloop-go"
)

// CloseFn 用于关闭追踪资源（如关闭 CozeLoop 客户端连接）。
type CloseFn func(ctx context.Context)

// 类型定义区
type (
	// EndSpanFn 用于结束一个追踪跨度（span）并记录输出。
	EndSpanFn func(ctx context.Context, output any)

	// StartSpanFn 用于开始一个追踪跨度（span）。
	// 返回新的上下文和结束函数。
	StartSpanFn func(ctx context.Context, name string, input any) (nCtx context.Context, endFn EndSpanFn)
)

// AppendCozeLoopCallbackIfConfigured 根据配置决定是否启用 CozeLoop 链路追踪。
//
// 功能说明：
// 检查环境变量 COZELOOP_WORKSPACE_ID 和 COZELOOP_API_TOKEN 是否都已设置：
// 1. 两者都设置：初始化 CozeLoop 客户端，注册全局回调处理器，返回关闭函数和 span 函数
// 2. 任一未设置：返回空操作函数，不启用追踪
//
// 参数：
//   - _: 上下文（未使用）
//
// 返回值：
//   - closeFn: 关闭函数，程序结束时调用以释放追踪资源
//   - startSpanFn: 开始追踪 span 的函数，用于手动记录自定义追踪区间
func AppendCozeLoopCallbackIfConfigured(_ context.Context) (closeFn CloseFn, startSpanFn StartSpanFn) {
	// 读取环境变量配置
	// COZELOOP_WORKSPACE_ID: 工作空间 ID（从 https://loop.coze.cn 获取）
	wsID := os.Getenv("COZELOOP_WORKSPACE_ID")
	apiKey := os.Getenv("COZELOOP_API_TOKEN")

	// 如果任一配置为空，不启用追踪，返回空操作函数
	if wsID == "" || apiKey == "" {
		return func(ctx context.Context) {}, buildStartSpanFn(nil)
	}

	// 创建 CozeLoop 客户端
	client, err := cozeloop.NewClient(
		cozeloop.WithWorkspaceID(wsID), // 设置工作空间 ID
		cozeloop.WithAPIToken(apiKey),  // 设置 API 令牌
	)
	if err != nil {
		// 客户端创建失败时终止程序
		log.Fatalf("cozeloop.NewClient failed, err: %v", err)
	}

	// 创建 CozeLoop 回调处理器并注册为全局处理器
	// 这样所有 eino 组件的调用都会被自动追踪
	handler := ccb.NewLoopHandler(client)
	callbacks.AppendGlobalHandlers(handler)

	// 返回客户端关闭函数和 span 构建函数
	return client.Close, buildStartSpanFn(client)
}

// buildStartSpanFn 构建一个开始追踪 span 的函数。
//
// 功能说明：
// 返回一个 StartSpanFn 函数，该函数：
// 1. 如果客户端为 nil，返回空操作（不追踪）
// 2. 否则，在上下文中开启一个新的 span，并返回对应的结束函数
//
// 参数：
//   - client: CozeLoop 客户端（可为 nil，此时返回空操作）
//
// 返回值：
//   - StartSpanFn: 开始追踪 span 的函数
func buildStartSpanFn(client cozeloop.Client) StartSpanFn {
	return func(ctx context.Context, name string, input any) (nCtx context.Context, endFn EndSpanFn) {
		// 客户端为 nil 时，返回空操作函数
		if client == nil {
			return ctx, func(ctx context.Context, output any) {}
		}

		// 开始一个名为 name、类型为 "custom" 的追踪 span
		nCtx, span := client.StartSpan(ctx, name, "custom")

		// 记录 span 的输入数据
		span.SetInput(ctx, input)

		// 返回新的上下文和结束函数
		return nCtx, buildEndSpanFn(span)
	}
}

// buildEndSpanFn 构建一个结束追踪 span 的函数。
//
// 功能说明：
// 返回一个 EndSpanFn 函数，该函数：
// 1. 如果 span 为 nil，直接返回（不进行任何操作）
// 2. 否则，记录输出数据并结束 span
//
// 参数：
//   - span: 要结束的追踪 span（可为 nil）
//
// 返回值：
//   - EndSpanFn: 结束追踪 span 的函数
func buildEndSpanFn(span cozeloop.Span) EndSpanFn {
	return func(ctx context.Context, output any) {
		// span 为 nil 时直接返回
		if span == nil {
			return
		}

		// 记录 span 的输出数据
		span.SetOutput(ctx, output)

		// 结束 span，将数据提交到 CozeLoop 平台
		span.Finish(ctx)
	}
}
