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
// 本文件演示了 eino ADK 的代理转移（Transfer）功能。
// 转移功能允许一个路由代理（Router Agent）将用户请求分发（转发）
// 给不同的子代理处理，从而实现任务的智能路由。
//
// 主要功能：
// 1. 创建三个子代理：天气代理（WeatherAgent）、聊天代理（ChatAgent）、路由代理（RouterAgent）
// 2. 将天气代理和聊天代理注册为路由代理的子代理
// 3. 演示路由代理如何根据用户查询内容将请求分配给合适的子代理
// 4. 演示路由失败的情况（无法匹配任何子代理）
//
// 场景演示：
// - 查询天气：路由代理将请求转发给天气代理
// - 无法路由：订机票等无法匹配的请求，路由代理将返回错误或通用响应
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印工具
// - github.com/cloudwego/eino-examples/adk/intro/transfer/subagents: 子代理定义

package main

import (
	"context"
	"log"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/intro/transfer/subagents"
)

// main 函数是程序的入口点，演示了代理转移（Transfer）功能。
//
// 功能说明：
// 1. 创建天气代理、聊天代理和路由代理
// 2. 将天气代理和聊天代理配置为路由代理的子代理
// 3. 演示路由代理的智能分发功能
//
// 执行流程：
// a. 创建三个子代理
// b. 使用 SetSubAgents 将子代理注册到路由代理
// c. 创建 Runner 执行代理
// d. 查询天气 - 测试路由到天气代理
// e. 查询订机票 - 测试路由失败的情况
//
// 参数：无
// 返回值：无
func main() {
	// 创建天气代理（WeatherAgent）
	// 该代理专门处理天气相关的查询
	weatherAgent := subagents.NewWeatherAgent()

	// 创建聊天代理（ChatAgent）
	// 该代理处理通用对话
	chatAgent := subagents.NewChatAgent()

	// 创建路由代理（RouterAgent）
	// 该代理负责将用户请求分发给合适的子代理
	routerAgent := subagents.NewRouterAgent()

	// 创建背景上下文
	ctx := context.Background()

	// 将子代理注册到路由代理
	// SetSubAgents 将 chatAgent 和 weatherAgent 注册为 routerAgent 的子代理
	// 路由代理会根据用户查询内容选择将请求转发给哪个子代理
	a, err := adk.SetSubAgents(ctx, routerAgent, []adk.Agent{chatAgent, weatherAgent})
	if err != nil {
		log.Fatal(err)
	}

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 启用流式处理，可在此禁用
		Agent:           a,    // 使用已配置子代理的根代理
	})

	// 第一个场景：查询天气
	// 路由代理应根据 "weather" 关键词将请求转发给天气代理
	println("\n\n>>>>>>>>>query weather<<<<<<<<<")
	iter := runner.Query(ctx, "What's the weather in Beijing?")
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatal(event.Err)
		}

		// 打印路由事件，展示代理之间的转移过程
		prints.Event(event)
	}

	// 第二个场景：路由失败
	// 订机票的请求无法匹配任何子代理的功能范围，演示路由失败的处理方式
	println("\n\n>>>>>>>>>failed to route<<<<<<<<<")
	iter = runner.Query(ctx, "Book me a flight from New York to London tomorrow.")
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatal(event.Err)
		}
		// 打印事件，观察路由失败时的输出
		prints.Event(event)
	}
}
