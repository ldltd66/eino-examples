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
// 本文件定义了三个用于演示代理转移（Transfer）功能的子代理：
// 1. WeatherAgent（天气代理）：使用 get_weather 工具查询指定城市的天气
// 2. ChatAgent（聊天代理）：处理通用对话，不依赖任何特定工具
// 3. RouterAgent（路由代理）：分析用户请求，将任务转移给最合适的专家代理
//
// 这三个代理配合 main 文件中的 SetSubAgents 使用，
// 演示了如何让一个路由代理根据用户请求智能地调度子代理执行任务。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建

package subagents

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// GetWeatherInput 定义 get_weather 工具的输入参数结构。
// 包含要查询天气的城市名称。
type GetWeatherInput struct {
	City string `json:"city"` // 城市名称
}

// NewWeatherAgent 创建并返回一个天气查询代理（WeatherAgent）。
//
// 功能说明：
// 该代理的核心功能是查询指定城市的当前天气：
// 1. 创建一个 get_weather 工具，模拟返回指定城市的天气信息
// 2. 创建一个 ChatModelAgent，绑定 get_weather 工具
// 3. 指令明确要求代理使用工具查询天气并直接向用户报告结果
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的天气查询代理
func NewWeatherAgent() adk.Agent {
	// 创建天气查询工具
	// 使用函数推断工具，模型可根据城市名称调用此工具
	weatherTool, err := utils.InferTool(
		"get_weather", // 工具名称
		"Gets the current weather for a specific city.", // 工具描述
		// 工具执行函数：模拟返回城市的天气数据
		func(ctx context.Context, input *GetWeatherInput) (string, error) {
			return fmt.Sprintf(`the temperature in %s is 25°C`, input.City), nil
		},
	)
	if err != nil {
		log.Fatal(err)
	}

	// 创建天气查询代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "WeatherAgent",
		Description: "This agent can get the current weather for a given city.",
		// 指令：只负责查询天气并报告结果
		Instruction: `Your sole purpose is to get the current weather for a given city by using the 'get_weather' tool.
After calling the tool, report the result directly to the user.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 绑定天气查询工具
				Tools: []tool.BaseTool{weatherTool},
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewChatAgent 创建并返回一个通用聊天代理（ChatAgent）。
//
// 功能说明：
// 该代理用于处理通用对话场景，不依赖任何特定工具：
// 1. 处理日常闲聊和一般性问题
// 2. 不处理需要特定工具的专项任务（如查询天气）
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的聊天代理
func NewChatAgent() adk.Agent {
	// 创建通用聊天代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "ChatAgent",
		Description: "A general-purpose agent for handling conversational chat.",
		// 指令：作为友好的对话助手，处理一般闲聊和问题
		Instruction: `You are a friendly conversational assistant.
Your role is to handle general chit-chat and answer questions that are not related to any specific tool-based tasks.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewRouterAgent 创建并返回一个路由代理（RouterAgent）。
//
// 功能说明：
// 该代理是代理转移（Transfer）功能的核心，负责智能路由：
// 1. 分析用户的请求内容
// 2. 将请求转移给最合适的专家代理（天气代理或聊天代理）
// 3. 当没有代理能处理任务时，告知用户无法处理
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的路由代理
func NewRouterAgent() adk.Agent {
	// 创建路由代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "RouterAgent",
		Description: "A manual router that transfers tasks to other expert agents.",
		// 指令：作为智能任务路由器，将请求分配给最合适的专家代理
		Instruction: `You are an intelligent task router.
Your responsibility is to analyze the user's request and delegate it to the most appropriate expert agent.
If no Agent can handle the task, simply inform the user it cannot be processed.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}
