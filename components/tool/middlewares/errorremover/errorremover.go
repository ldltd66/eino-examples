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

// Package errorremover 提供了一个工具中间件，用于捕获工具调用过程中的错误，
// 并将错误转换为自定义的成功消息返回。
//
// 核心功能：
//   - 捕获工具调用过程中的错误
//   - 将错误格式化为描述性消息
//   - 返回为成功的 ToolOutput，避免错误向上传播
//   - 支持 Invokable 和 Streamable 两种工具调用模式
//
// 使用场景：
//   - 当工具调用失败时，希望返回一个友好的错误描述而非传播错误
//   - 需要在工具调用失败时提供降级响应
//
// 注意：中间件中的 InterruptRerunError 会被特殊处理，不会被捕获。
// Run: go run ./components/tool/middlewares/errorremover/example

package errorremover

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// removeErrorHandler 是错误处理函数，生成描述错误的字符串消息。
// 格式为 "Failed to call tool '{工具名}', error message: '{错误信息}'"。
func removeErrorHandler(ctx context.Context, in *compose.ToolInput, err error) string {
	return fmt.Sprintf("Failed to call tool '%s', error message: '%s'", in.Name, err.Error())
}

// Invokable 为非流式工具创建中间件端点，捕获错误并返回自定义成功消息。
func Invokable(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
	return func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		// 执行下一个中间件或实际工具
		output, err := next(ctx, in)
		if err != nil {
			// InterruptRerunError 是特殊的重试错误，不应被捕获
			if _, ok := compose.IsInterruptRerunError(err); ok {
				return nil, err
			}
			// 生成自定义错误消息并包装为成功的输出
			result := removeErrorHandler(ctx, in, err)
			return &compose.ToolOutput{Result: result}, nil
		}
		return output, nil
	}
}

// Streamable 为流式工具创建中间件端点，捕获错误并返回包含自定义消息的流。
func Streamable(next compose.StreamableToolEndpoint) compose.StreamableToolEndpoint {
	return func(ctx context.Context, in *compose.ToolInput) (*compose.StreamToolOutput, error) {
		// 执行下一个中间件或实际工具
		streamOutput, err := next(ctx, in)
		if err != nil {
			// InterruptRerunError 是特殊的重试错误，不应被捕获
			if _, ok := compose.IsInterruptRerunError(err); ok {
				return nil, err
			}
			// 生成自定义错误消息并包装为成功的流输出
			result := removeErrorHandler(ctx, in, err)
			return &compose.StreamToolOutput{Result: schema.StreamReaderFromArray([]string{result})}, nil
		}
		return streamOutput, nil
	}
}

// Middleware 构建并返回一个完整的 ToolMiddleware。
// 该中间件用于捕获工具执行中的错误，并将它们替换为成功的输出。
func Middleware() compose.ToolMiddleware {
	return compose.ToolMiddleware{Invokable: Invokable, Streamable: Streamable}
}
