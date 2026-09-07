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
// 本文件构建"旅行规划代理"，演示如何通过 ModelRetryConfig 自动重试：
// 当模型的 Responses API 输出因达到 max_output_tokens 上限而"不完整"时，
// 重试配置会自动逐级提高 max_output_tokens（4096 -> 8192 -> 16384）重新生成。
//
// 代理特点：
// 1. 绑定一个本地工具 travel_route（见 tools.go）；
// 2. 指令要求只调用该工具一次，工具返回 status=complete 后直接基于路线写中文答案；
// 3. MaxIterations=6 限制模型-工具循环次数；
// 4. 重试逻辑抽取自 retry.go 的 newMaxOutputTokenRetryConfig，并传入响应检查器 inspect。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/model: 模型接口（AgenticModel）
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 消息结构（AgenticMessage）
package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// newTravelAgent 创建并返回"旅行规划代理"（类型化，消息类型为 AgenticMessage）。
//
// 参数：
//   - ctx: 上下文
//   - model: AgenticModel 实例（由 caller 创建，支持 Responses API）
//   - inspect: 响应检查器，用于从输出消息中提取 status 与 reason（判断是否因 token 上限而不完整）
//
// 返回值：
//   - adk.TypedAgent[*schema.AgenticMessage]: 类型化代理
//   - error: 创建过程中的错误
func newTravelAgent(
	ctx context.Context,
	model einoModel.AgenticModel,
	inspect responseInspector,
) (adk.TypedAgent[*schema.AgenticMessage], error) {
	// 构建本地工具（travel_route）
	tools, err := buildTools()
	if err != nil {
		return nil, fmt.Errorf("build tools: %w", err)
	}

	// 组装代理：绑定模型、工具，配置基于 max_output_tokens 的重试策略
	agent, err := adk.NewTypedChatModelAgent[*schema.AgenticMessage](ctx, &adk.TypedChatModelAgentConfig[*schema.AgenticMessage]{
		Name:        "travel-agent-with-token-budget-retry",
		Description: "Plans a travel route with one local tool call and retries incomplete Responses API outputs by increasing max_output_tokens.",
		Instruction: agentInstruction(),
		Model:       model,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: tools,
			},
		},
		MaxIterations:    6,
		ModelRetryConfig: newMaxOutputTokenRetryConfig(retryMaxTokens, inspect),
	})
	if err != nil {
		return nil, fmt.Errorf("create ADK agent: %w", err)
	}

	return agent, nil
}

// agentInstruction 返回旅行规划代理的系统指令。
//
// 指令要点：
// - 给出最终回答前，必须且只能调用一次 travel_route 工具；
// - 工具返回 status=complete 后不再调用任何工具，直接依据返回的路线撰写最终答案；
// - 用中文输出结构化的实用行程。
//
// 返回值：
//   - string: 系统指令文本
func agentInstruction() string {
	return strings.TrimSpace(fmt.Sprintf(`
You are a travel planning agent.
Call the %s tool exactly once before giving the final answer.
After the tool returns status=complete, do not call any tool again; write the final answer directly from the returned route.
Answer in Chinese with a practical, structured travel itinerary.
`, travelRouteToolName))
}
