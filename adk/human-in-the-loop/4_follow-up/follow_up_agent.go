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
// 本文件构建"追问代理（FollowUpAgent）"，使用 FollowUpTool（见 common/tool/follow_up_tool.go）
// 向用户提问并从回答中提取所需信息：
// - 每次通过工具触发中断向用户提问（最多同时问 3 个问题）；
// - 提取成功则结束；提取失败则重新组织问题或复用未答问题再问；
// - 直到满足下列条件之一结束：
//   1. 成功提取所需信息；
//   2. 达到最大尝试次数（MaxIterations=10）；
//   3. 用户明确表示信息不可用或拒绝回答。
// - 结束后以陈述事实的口吻汇总提取到的信息返回，不做任何建议。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/tool: FollowUp 工具
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
)

// 追问代理行为概述（英文原文保留）：
// the follow-up agent uses the FollowUpTool to ask questions and fetch answers.
// It then needs to extract from answer required information.
// If failed to extract, it should formulate new questions and ask again.
// Until one of the following conditions is met:
// 1. Successfully extract required information.
// 2. Reach the maximum number of attempts.
// 3. The user explicitly indicates that the information is not available or refuse to answer.
// After that, the agent should summarize the information extracted and return it.

// NewFollowUpAgent 创建并返回"追问代理"。
//
// 返回值：
//   - adk.Agent: 追问代理
func NewFollowUpAgent() adk.Agent {
	ctx := context.Background()

	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "FollowUpAgent",
		Description: "An agent that can ask questions and extract information from answers",
		Instruction: `You are an expert question asker.
Based on the user's request, use the "FollowUpTool" to ask questions and extract information from answers.
If you failed to extract, you should formulate new questions or reuse the remaining unanswered questions and ask again.
Until one of the following conditions is met:
1. Successfully extracted required information.
2. The user explicitly indicates that the information is not available or refuse to answer.
After that, you should summarize the information extracted and return it in a matter of fact tone.
In your final response, DO NOT make any suggestions, just summarize the information extracted.
DO NOT ask more than 3 questions at a time.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{tool2.GetFollowUpTool()}, // 追问工具：提问+获取回答（中断）
			},
		},
		MaxIterations: 10, // 最多 10 轮"模型-工具"循环
	})
	if err != nil {
		log.Fatal(fmt.Errorf("failed to create chatmodel: %w", err))
	}

	return a
}
