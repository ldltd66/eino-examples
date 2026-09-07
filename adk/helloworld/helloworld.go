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
// 本文件是 eino ADK（Agent Development Kit）的入门示例程序。
// 它演示了如何使用 eino 框架创建一个简单的聊天机器人代理（Agent），
// 该代理可以与用户进行对话并返回响应。
//
// 主要功能：
// 1. 初始化 OpenAI 兼容的聊天模型
// 2. 创建一个 ChatModelAgent 代理
// 3. 使用 Runner 运行代理并与用户交互
// 4. 处理代理的响应事件
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/schema: 消息定义
// - github.com/cloudwego/eino-ext/components/model/openai: OpenAI 模型适配器

package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-ext/components/model/openai"
)

// main 函数是程序的入口点，演示了如何使用 eino ADK 创建一个简单的聊天机器人。
//
// 功能说明：
// 1. 初始化上下文环境
// 2. 配置并创建 OpenAI 兼容的聊天模型
// 3. 创建 ChatModelAgent 代理并配置其行为
// 4. 创建 Runner 来执行代理的对话流程
// 5. 运行代理并处理响应事件
//
// 参数：无
// 返回值：无
//
// 环境变量配置：
// - OPENAI_API_KEY: OpenAI API 密钥（必需）
// - OPENAI_MODEL: 使用的模型名称（如 "gpt-3.5-turbo"）
// - OPENAI_BASE_URL: OpenAI API 基础 URL（可选，用于自定义端点）
// - OPENAI_BY_AZURE: 是否使用 Azure OpenAI 服务（设置为 "true" 启用）
func main() {
	// 创建背景上下文，用于传递给所有异步操作
	ctx := context.Background()

	// 初始化 OpenAI 兼容的聊天模型
	// 使用环境变量配置 API 密钥、模型名称和基础 URL
	// 支持 Azure OpenAI 服务，通过环境变量控制
	model, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:  os.Getenv("OPENAI_API_KEY"),  // API 密钥
		Model:   os.Getenv("OPENAI_MODEL"),    // 模型名称
		BaseURL: os.Getenv("OPENAI_BASE_URL"), // API 基础 URL
		ByAzure: func() bool {
			return os.Getenv("OPENAI_BY_AZURE") == "true" // 是否使用 Azure
		}(),
	})
	if err != nil {
		// 模型初始化失败时，记录错误并退出程序
		log.Fatal(err)
	}

	// 创建 ChatModelAgent 代理
	// 配置代理的名称、描述、指令和使用的模型
	// 指令定义了代理的行为模式和响应风格
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "hello_agent",                                                              // 代理名称
		Description: "A friendly greeting assistant",                                            // 代理描述
		Instruction: "You are a friendly assistant. Please respond to the user in a warm tone.", // 代理指令
		Model:       model,                                                                      // 使用的聊天模型
	})
	if err != nil {
		// 代理创建失败时，记录错误并退出程序
		log.Fatal(err)
	}

	// 创建 Runner 来执行代理的对话流程
	// Runner 负责管理代理的执行上下文和事件处理
	// EnableStreaming 启用流式响应，可以实时获取代理的输出
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent, // 要执行的代理
		EnableStreaming: true,  // 启用流式处理
	})

	// 准备用户输入消息
	// 使用 schema.UserMessage 创建用户消息
	input := []adk.Message{
		schema.UserMessage("Hello, please introduce yourself."), // 用户问候消息
	}

	// 运行代理并处理响应事件
	// runner.Run 返回一个事件通道，包含代理的响应和状态更新
	events := runner.Run(ctx, input)
	for {
		// 从事件通道中获取下一个事件
		// 如果通道关闭，表示代理执行完成
		event, ok := events.Next()
		if !ok {
			break
		}

		// 检查事件中是否有错误
		if event.Err != nil {
			// 记录错误并中断循环
			log.Printf("错误: %v", event.Err)
			break
		}

		// 尝试从事件输出中获取消息
		// 如果事件包含消息输出，打印代理的响应内容
		if msg, err := event.Output.MessageOutput.GetMessage(); err == nil {
			fmt.Printf("Agent: %s\n", msg.Content)
		}
	}
}
