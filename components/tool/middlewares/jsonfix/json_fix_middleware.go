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

// Package jsonfix 提供了一个用于 Eino ToolsNode 的工具中间件，
// 在工具执行前修复 LLM（大语言模型）产生的格式异常的 JSON 参数。
//
// 使用方式：
//
//	conf := &compose.ToolsNodeConfig{
//	  Tools: []tool.BaseTool{yourTool},
//	  ToolCallMiddlewares: []compose.ToolMiddleware{jsonfix.Middleware()},
//	}
//
// 行为说明：
//   - 快速路径：输入已是合法 JSON 时直接返回原始参数
//   - 清理常见 LLM 输出标记，并隔离第一个 {...} 区域
//   - 仅当输入无效时才使用 jsonrepair 进行稳健修复
//   - 同时适用于可调用（invokable）和流式（streamable）工具
package jsonfix

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/compose"
	"github.com/kaptinlin/jsonrepair"
)

// FixJSON 是一个独立的辅助端点，返回修复后的 JSON 参数。
// 可用于诊断或独立使用，ToolsNode 应优先使用 Invokable/Streamable 中间件。
func FixJSON(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
	fixed := repair(in.Arguments)
	return &compose.ToolOutput{Result: fixed}, nil
}

// Invokable 包装非流式工具端点，在执行前清理（修复）JSON 参数。
// 通过 ToolCallMiddlewares 注册即可自动应用于可调用工具。
// 参数：
//   - next：下一个中间件端点或实际工具执行函数
//
// 返回值：
//   - compose.InvokableToolEndpoint：包装后的中间件端点
func Invokable(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
	return func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		in.Arguments = repair(in.Arguments)
		return next(ctx, in)
	}
}

// Streamable 包装流式工具端点，在执行前清理（修复）JSON 参数。
// 通过 ToolCallMiddlewares 注册即可自动应用于流式工具。
// 参数：
//   - next：下一个中间件端点或实际工具执行函数
//
// 返回值：
//   - compose.StreamableToolEndpoint：包装后的中间件端点
func Streamable(next compose.StreamableToolEndpoint) compose.StreamableToolEndpoint {
	return func(ctx context.Context, in *compose.ToolInput) (*compose.StreamToolOutput, error) {
		in.Arguments = repair(in.Arguments)
		return next(ctx, in)
	}
}

// Middleware 打包 Invokable 和 Streamable 两个包装器，方便使用。
// 返回值：
//   - compose.ToolMiddleware：包含 Invokable 和 Streamable 的完整中间件
func Middleware() compose.ToolMiddleware {
	return compose.ToolMiddleware{Invokable: Invokable, Streamable: Streamable}
}

// repair 尝试先进行最小化处理（合法性检查、区域隔离），仅在必要时使用 jsonrepair。
// 会清理常见的 LLM 输出标记。
//
// 修复策略（按顺序）：
//  1. 快速路径：输入是合法 JSON（以 { 开头以 } 结尾）时直接返回
//  2. 区域隔离：提取第一个 {...} 区域，如果该区域是合法 JSON 则返回
//  3. 清理标记：移除 <|FunctionCallBegin|>、<|FunctionCallEnd|> 等 LLM 常用标记
//  4. 补全括号：如果只有一侧括号则补全
//  5. 稳健修复：使用 jsonrepair 库进行最后的兜底修复
//
// 参数：
//   - input：待修复的原始 JSON 字符串
//
// 返回值：
//   - string：修复后的 JSON 字符串
func repair(input string) string {
	s := strings.TrimSpace(input)
	// 快速路径：输入已是完整合法的 JSON 对象，直接返回
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") && json.Valid([]byte(s)) {
		return s
	}

	// 区域隔离：提取第一个 {...} 区域，如果该区域是合法 JSON 则直接返回
	i := strings.IndexByte(s, '{')
	j := strings.LastIndexByte(s, '}')
	if i >= 0 && j >= i {
		sub := s[i : j+1]
		if json.Valid([]byte(sub)) {
			return sub
		}
		s = sub
	}

	// 清理 LLM 常用输出标记，如 <|FunctionCallBegin|> 等
	s = strings.TrimPrefix(s, "<|FunctionCallBegin|>")
	s = strings.TrimSuffix(s, "<|FunctionCallEnd|>")
	s = strings.TrimPrefix(s, "<think>")

	// 清理后再次验证是否为合法 JSON，合法则直接返回
	if json.Valid([]byte(s)) {
		return s
	}
	// 启发式修复：如果只有一侧存在花括号，则补全另一侧
	if !strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		s = "{" + s
	} else if strings.HasPrefix(s, "{") && !strings.HasSuffix(s, "}") {
		s = s + "}"
	}
	out, err := jsonrepair.JSONRepair(s)
	if err != nil {
		return s
	}
	return out
}
