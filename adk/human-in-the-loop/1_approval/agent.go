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
// 本文件构建"票务预订代理"，演示人工审批（Approval）机制：
// 把 BookTicket 工具用 InvokableApprovableTool 包装，工具调用前会触发中断，
// 等待用户输入 Y/N 审批后再恢复执行。为演示工具的 JSON 参数约束，
// 指令明确要求 passenger_phone_number 必须以字符串（带双引号的 JSON）传递。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断辅助
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/tool: 审批包装器
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
)

// NewTicketBookingAgent 创建并返回"票务预订代理"（TicketBooker）。
//
// 功能说明：
// 1. 定义 BookTicket 工具的输入结构 bookInput（地点、乘客姓名、乘客电话号码）；
// 2. 通过 utils.InferTool 创建 BookTicket 工具（返回固定 "success"）；
// 3. 用 InvokableApprovableTool 包装工具，使每次调用都需人工审批；
// 4. 指令强调手机号必须用字符串（双引号）传递，满足工具的 JSON schema（type=string）。
//
// 返回值：
//   - adk.Agent: 票务预订代理
func NewTicketBookingAgent() adk.Agent {
	ctx := context.Background()

	// bookInput 定义 BookTicket 工具的输入参数结构。
	type bookInput struct {
		Location             string `json:"location"`                                        // 目的地
		PassengerName        string `json:"passenger_name"`                                  // 乘客姓名
		PassengerPhoneNumber string `json:"passenger_phone_number" jsonschema:"type=string"` // 乘客电话号码（必须为字符串类型）
	}

	// 通过函数签名推断创建 BookTicket 工具
	getWeather, err := utils.InferTool(
		"BookTicket",
		"this tool can book ticket of the specific location",
		func(ctx context.Context, input bookInput) (output string, err error) {
			return "success", nil
		},
	)
	if err != nil {
		log.Fatal(err)
	}

	// 构建代理，把审批包装后的工具注册给模型
	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "TicketBooker",
		Description: "An agent that can book tickets",
		Instruction: `You are an expert ticket booker.
Based on the user's request, use the "BookTicket" tool to book tickets.
Strict rules you must follow without exception:
1. All fields must be filled as string type.
2. **passenger_phone_number MUST be a string, wrapped in double quotes**.
   Example: "1234567" NOT 1234567.
   NEVER pass it as integer/number.
3. When calling tool, output MUST be valid JSON string for phone number.
4. Do NOT omit quotes, do NOT use number type.
`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{
					&tool2.InvokableApprovableTool{InvokableTool: getWeather}, // 审批包装：工具调用触发人工审批中断
				},
			},
		},
	})
	if err != nil {
		log.Fatal(fmt.Errorf("failed to create chatmodel: %w", err))
	}

	return a
}
