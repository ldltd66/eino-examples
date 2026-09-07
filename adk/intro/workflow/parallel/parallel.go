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
// 本文件演示了 eino ADK 的并行工作流（Parallel Workflow）功能。
// 并行工作流允许多个子代理同时并行执行任务，各自独立收集数据，
// 最后汇总结果。这种方式适合需要从多个来源并发获取信息的场景。
//
// 主要功能：
// 1. 创建一个并行代理（DataCollectionAgent），包含三个子代理
// 2. 三个子代理并行收集不同类型的数据（股市、新闻、社交媒体）
// 3. 收集市场研究报告并将结果汇总给用户
//
// 数据源子代理：
// - StockDataCollectionAgent: 收集股票数据
// - NewsDataCollectionAgent: 收集新闻数据
// - SocialMediaInfoCollectionAgent: 收集社交媒体信息
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印工具
// - github.com/cloudwego/eino-examples/adk/common/trace: 链路追踪工具
// - github.com/cloudwego/eino-examples/adk/intro/workflow/parallel/subagents: 并行子代理定义

package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/adk/intro/workflow/parallel/subagents"
)

// main 函数是程序的入口点，演示了并行工作流的基本用法。
//
// 功能说明：
// 1. 配置可选的 Coze 链路追踪回调
// 2. 创建并行代理（DataCollectionAgent）及其子代理
// 3. 执行市场调研查询，三个数据收集子代理并行执行
// 4. 处理并打印代理的响应事件
//
// 执行流程：
// a. 初始化链路追踪
// b. 创建并行代理和三个数据收集子代理
// c. 执行查询 "give me today's market research"
// d. 并行子代理各自收集数据
// e. 汇总并输出结果
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 配置可选的 Coze 链路追踪
	// 如果配置了相关的环境变量，将启用链路追踪功能
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx) // 程序结束时关闭追踪

	// 创建并行代理（DataCollectionAgent）
	// ParallelAgent 会将查询同时分发给所有子代理并行执行
	a, err := adk.NewParallelAgent(ctx, &adk.ParallelAgentConfig{
		Name:        "DataCollectionAgent",
		Description: "Data Collection Agent could collect data from multiple sources.",
		// 配置三个并行执行的子代理
		SubAgents: []adk.Agent{
			subagents.NewStockDataCollectionAgent(),       // 股票数据收集
			subagents.NewNewsDataCollectionAgent(),        // 新闻数据收集
			subagents.NewSocialMediaInfoCollectionAgent(), // 社交媒体信息收集
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 定义市场调研查询
	query := "give me today's market research"

	// 开始一个追踪 span，用于记录整个查询过程的执行时间
	ctx, endSpanFn := startSpanFn(ctx, "layered-supervisor", query)

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 启用流式处理，可在此禁用
		Agent:           a,
	})

	// 执行市场调研查询
	// 并行代理会将此查询分发给所有子代理
	iter := runner.Query(ctx, query)

	// 用于记录最后一条消息，供追踪 span 使用
	var lastMessage adk.Message

	// 处理代理的响应事件，直到事件流结束
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			fmt.Printf("Error: %v\n", event.Err)
			break
		}

		// 打印事件信息
		prints.Event(event)

		// 记录最后一条输出消息，用于链路追踪
		if event.Output != nil {
			if msg, _, getErr := adk.GetMessage(event); getErr == nil {
				lastMessage = msg
			}
		}
	}

	// 结束追踪 span，记录本次查询的最终结果
	endSpanFn(ctx, lastMessage)
}
