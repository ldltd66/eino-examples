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

// 文件功能说明：
// 本文件负责创建 AgenticModel（支持服务端工具、思考/推理的模型）并生成运行选项。
//
// 支持的模型提供方（通过环境变量 AGENTIC_MODEL_PROVIDER 选择，缺省为 "ark"）：
// 1. providerARK（ark）：
//   - 使用 agenticark 创建 AgenticModel，需设置 ARK_API_KEY、ARK_MODEL_ID，
//     可选 ARK_BASE_URL；
//   - 运行选项 arkRunOptions：启用 Thinking 与高努力度 Reasoning，最多 6 次工具调用，
//     关闭并行工具调用，并挂载服务端 web_search 工具（搜索引擎 + 头条来源，最多 6 条结果）。
//
// 2. providerOpenAI（openai）：
//   - 使用 agenticopenai 创建 AgenticModel，需设置 OPENAI_API_KEY、OPENAI_MODEL_ID，
//     可选 OPENAI_BASE_URL；
//   - 运行选项 openAIRunOptions：启用低努力度 detailed 概括的 Reasoning，最多 6 次工具调用，
//     关闭并行工具调用，并挂载服务端 web_search 工具。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/agenticark: 火山引擎 ARK 的 AgenticModel 实现
// - github.com/cloudwego/eino-ext/components/model/agenticopenai: OpenAI 的 AgenticModel 实现
// - github.com/cloudwego/eino/components/model: eino 模型接口
// - github.com/openai/openai-go/v3/responses: OpenAI Responses 参数类型
// - github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses: ARK Responses 参数类型
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino-ext/components/model/agenticopenai"
	einoModel "github.com/cloudwego/eino/components/model"
	openaiResponses "github.com/openai/openai-go/v3/responses"
	arkResponses "github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses"
)

const (
	providerARK    = "ark"    // 火山引擎 ARK 提供方标识
	providerOpenAI = "openai" // OpenAI 提供方标识
)

// newAgenticModel 根据环境变量 AGENTIC_MODEL_PROVIDER 创建对应的 AgenticModel 实例。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - einoModel.AgenticModel: AgenticModel 实例
//   - error: 提供方不支持或创建失败时的错误
func newAgenticModel(ctx context.Context) (einoModel.AgenticModel, error) {
	provider := selectedAgenticProvider()
	switch provider {
	case providerARK:
		return newARKAgenticModel(ctx)
	case providerOpenAI:
		return newOpenAIAgenticModel(ctx)
	default:
		return nil, fmt.Errorf("unsupported AGENTIC_MODEL_PROVIDER %q, expected %q or %q",
			provider, providerARK, providerOpenAI)
	}
}

// newARKAgenticModel 创建火山引擎 ARK 的 AgenticModel。
//
// 需要的环境变量：
// - ARK_API_KEY: 必填，API 密钥
// - ARK_MODEL_ID: 必填，模型 ID
// - ARK_BASE_URL: 可选，自定义接口地址
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - einoModel.AgenticModel: ARK AgenticModel 实例
//   - error: 环境变量缺失或创建失败时的错误
func newARKAgenticModel(ctx context.Context) (einoModel.AgenticModel, error) {
	timeout := 3 * time.Minute // 单次请求超时：3 分钟

	// 读取必填环境变量
	apiKey, err := requiredEnv("ARK_API_KEY")
	if err != nil {
		return nil, err
	}
	model, err := requiredEnv("ARK_MODEL_ID")
	if err != nil {
		return nil, err
	}

	return agenticark.New(ctx, &agenticark.Config{
		APIKey:  apiKey,
		Model:   model,
		BaseURL: os.Getenv("ARK_BASE_URL"),
		Timeout: &timeout,
	})
}

// newOpenAIAgenticModel 创建 OpenAI 的 AgenticModel。
//
// 需要的环境变量：
// - OPENAI_API_KEY: 必填，API 密钥
// - OPENAI_MODEL_ID: 必填，模型 ID
// - OPENAI_BASE_URL: 可选，自定义接口地址
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - einoModel.AgenticModel: OpenAI AgenticModel 实例
//   - error: 环境变量缺失或创建失败时的错误
func newOpenAIAgenticModel(ctx context.Context) (einoModel.AgenticModel, error) {
	timeout := 3 * time.Minute // 单次请求超时：3 分钟

	// 读取必填环境变量
	apiKey, err := requiredEnv("OPENAI_API_KEY")
	if err != nil {
		return nil, err
	}
	model, err := requiredEnv("OPENAI_MODEL_ID")
	if err != nil {
		return nil, err
	}

	return agenticopenai.New(ctx, &agenticopenai.Config{
		APIKey:  apiKey,
		Model:   model,
		BaseURL: os.Getenv("OPENAI_BASE_URL"),
		Timeout: &timeout,
		// 额外包含 web_search 动作调用来源与加密推理内容
		Include: []openaiResponses.ResponseIncludable{
			openaiResponses.ResponseIncludableWebSearchCallActionSources,
			openaiResponses.ResponseIncludableReasoningEncryptedContent,
		},
	})
}

// agenticRunOptions 根据选中的提供方返回对应的运行选项集合。
//
// 返回值：
//   - []einoModel.Option: 模型运行选项（服务端工具、思考/推理等）
func agenticRunOptions() []einoModel.Option {
	switch selectedAgenticProvider() {
	case providerOpenAI:
		return openAIRunOptions() // OpenAI 专属选项
	default:
		return arkRunOptions() // 默认（ARK）选项
	}
}

// arkRunOptions 返回 ARK 提供方的运行选项：
// 最大 8192 个输出 token、启用 Thinking、高努力度 Reasoning、
// 最多 6 次工具调用、关闭并行工具调用、挂载 web_search 服务端工具。
//
// 返回值：
//   - []einoModel.Option: ARK 运行选项
func arkRunOptions() []einoModel.Option {
	return []einoModel.Option{
		einoModel.WithMaxTokens(8192),
		// 启用思考模式
		agenticark.WithThinking(&arkResponses.ResponsesThinking{
			Type: arkResponses.ThinkingType_enabled.Enum(),
		}),
		// 高努力度推理
		agenticark.WithReasoning(&arkResponses.ResponsesReasoning{
			Effort: arkResponses.ReasoningEffort_high,
		}),
		// 一次响应最多发起 6 次工具调用，且不允许并行
		agenticark.WithMaxToolCalls(6),
		agenticark.WithParallelToolCalls(false),
		// 挂载服务端 web_search 工具：最多 6 条结果、最多 3 个关键词，来源为搜索引擎与头条
		agenticark.WithServerTools([]*agenticark.ServerToolConfig{
			{
				WebSearch: &arkResponses.ToolWebSearch{
					Type:       arkResponses.ToolType_web_search,
					Limit:      ptrOf[int64](6),
					MaxKeyword: ptrOf[int32](3),
					Sources: []arkResponses.SourceType_Enum{
						arkResponses.SourceType_search_engine,
						arkResponses.SourceType_toutiao,
					},
				},
			},
		}),
	}
}

// openAIRunOptions 返回 OpenAI 提供方的运行选项：
// 最大 8192 个输出 token、低努力度 detailed 概括的 Reasoning、
// 最多 6 次工具调用、关闭并行工具调用、挂载 web_search 服务端工具。
//
// 返回值：
//   - []einoModel.Option: OpenAI 运行选项
func openAIRunOptions() []einoModel.Option {
	return []einoModel.Option{
		einoModel.WithMaxTokens(8192),
		// 低努力度推理，并输出详细摘要
		agenticopenai.WithReasoning(&openaiResponses.ReasoningParam{
			Effort:  openaiResponses.ReasoningEffortLow,
			Summary: openaiResponses.ReasoningSummaryDetailed,
		}),
		// 一次响应最多发起 6 次工具调用，且不允许并行
		agenticopenai.WithMaxToolCalls(6),
		agenticopenai.WithParallelToolCalls(false),
		// 挂载服务端 web_search 工具
		agenticopenai.WithServerTools([]*agenticopenai.ServerToolConfig{
			{
				WebSearch: &openaiResponses.WebSearchToolParam{
					Type: openaiResponses.WebSearchToolTypeWebSearch,
				},
			},
		}),
	}
}

// selectedAgenticProvider 读取环境变量 AGENTIC_MODEL_PROVIDER 并返回其小写归一化值，
// 未设置时默认为 "ark"。
//
// 返回值：
//   - string: 选中的模型提供方标识
func selectedAgenticProvider() string {
	provider := strings.TrimSpace(strings.ToLower(os.Getenv("AGENTIC_MODEL_PROVIDER")))
	if provider == "" {
		return providerARK // 缺省使用 ARK
	}
	return provider
}

// requiredEnv 读取指定的必填环境变量，去掉首尾空白；为空时返回错误。
//
// 参数：
//   - name: 环境变量名
//
// 返回值：
//   - string: 环境变量值
//   - error: 未设置（为空）时返回错误
func requiredEnv(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

// ptrOf 返回任意值 v 的指针，用于构造指针类型的配置字段。
func ptrOf[T any](v T) *T {
	return &v
}
