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
// 本文件构建"票务代理"，演示"审查并编辑（Review-and-Edit）"机制：
// 把 BookTicket 工具用 InvokableReviewEditTool 包装，工具调用前触发中断，
// 让用户审查调用参数。用户可选：
// - 直接提供修改后的参数 JSON（EditedArgumentsInJSON）；
// - 输入 "no need to edit" 表示无需修改，直接执行；
// - 输入 "n" 表示不批准并附原因（DisapproveReason）。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/tool: 审查-编辑包装器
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

// NewTicketAgent 创建并返回"票务代理"（TicketBooker）。
//
// 功能说明：
// 1. NewBookTicketTool() 创建基础 BookTicket 工具（见 tool.go）；
// 2. 用 InvokableReviewEditTool 包装工具：每次工具调用前触发审查-编辑中断；
// 3. 指令说明：信息充足时直接调用 BookTicket，缺信息时向用户询问。
//
// 返回值：
//   - adk.Agent: 票务代理
func NewTicketAgent() adk.Agent {
	ctx := context.Background()

	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "TicketBooker",
		Description: "An agent that can book tickets",
		Instruction: `You are an expert ticket booker. Your goal is to book a ticket for a user.
If you have enough information (e.g., location, passenger name, etc.), use the 'BookTicket' tool to book the ticket.
If you are missing information, you should ask the user for it.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{&tool2.InvokableReviewEditTool{InvokableTool: NewBookTicketTool()}}, // 审查-编辑包装：工具调用前需人工审查
			},
		},
	})
	if err != nil {
		log.Fatal(fmt.Errorf("failed to create chatmodel: %w", err))
	}

	return a
}
