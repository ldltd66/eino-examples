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
// 本文件是"动态工具搜索（dynamictool/toolsearch）"中间件的示例程序：
// 演示当工具库很大时，不需要把所有工具一次性注册给模型，
// 而是通过 toolsearch 中间件根据用户请求动态挑选最相关的工具再注入调用。
//
// 流程：
// 1. 创建两组动态工具（天气类 weatherTools + 金融类 financeTools）并合并；
// 2. 用 toolsearch.New 创建工具搜索中间件，传入全部动态工具；
// 3. 把中间件挂到代理的 Handlers 上（模型只暴露中间件筛选出的相关工具）；
// 4. 使用 ARK 大模型构建代理，运行查询（"What's the weather in Beijing?"），
//    中间件会自动匹配天气相关工具（get_weather / get_forecast）供模型调用。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/ark: 火山引擎 ARK 模型
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/middlewares/dynamictool/toolsearch: 动态工具搜索中间件
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/dynamictool/toolsearch"

	"github.com/cloudwego/eino-examples/adk/common/prints"
)

func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 准备动态工具库：天气工具 + 金融工具
	weatherTools := createWeatherTools()
	financeTools := createFinanceTools()
	allDynamicTools := append(weatherTools, financeTools...)

	// 创建工具搜索中间件：它会在每次模型调用前根据用户意图从工具库中筛选最相关的工具
	toolSearchMiddleware, err := toolsearch.New(ctx, &toolsearch.Config{
		DynamicTools: allDynamicTools,
	})
	if err != nil {
		fmt.Printf("failed to create tool search middleware: %v\n", err)
		return
	}

	// 创建 ARK 大模型（需要 ARK_API_KEY 与 ARK_MODEL 环境变量）
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey: os.Getenv("ARK_API_KEY"),
		Model:  os.Getenv("ARK_MODEL"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// 构建代理，并把工具搜索中间件挂载到 Handlers
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "tool_search_agent",
		Description: "An agent that can dynamically search and use tools from a large tool library",
		Instruction: `You are a helpful assistant.`,
		Model:       chatModel,
		Handlers: []adk.ChatModelAgentMiddleware{
			toolSearchMiddleware,
		},
	})
	if err != nil {
		fmt.Printf("failed to create agent: %v\n", err)
		return
	}

	// 创建 Runner 并运行查询（询问北京天气，中间件会匹配到天气相关工具）
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	iter := runner.Query(ctx, "What's the weather in Beijing?")
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		prints.Event(event)
	}
}
