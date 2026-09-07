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
// 本文件演示了 eino ADK 的顺序工作流（Sequential Workflow）功能。
// 顺序工作流会将任务按顺序依次传递给各个子代理执行，
// 前一个子代理的输出会成为后一个子代理的输入，形成流水线处理。
//
// 主要功能：
// 1. 创建一个顺序代理（ResearchAgent），包含两个子代理
// 2. 规划子代理（PlanAgent）负责制定写作计划
// 3. 写作子代理（WriterAgent）根据计划撰写研究报告
//
// 执行流程：
// a. 用户查询传入 ResearchAgent
// b. PlanAgent 分析主题并生成写作计划
// c. WriterAgent 根据计划撰写完整的报告
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/trace: 链路追踪工具
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印工具
// - github.com/cloudwego/eino-examples/adk/intro/workflow/sequential/subagents: 顺序子代理定义

package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/intro/workflow/sequential/subagents"
)

// main 函数是程序的入口点，演示了顺序工作流的用法。
//
// 功能说明：
// 1. 配置可选的 Coze 链路追踪回调
// 2. 创建顺序代理（ResearchAgent），包含规划子代理和写作子代理
// 3. 执行研究主题查询，依次经过规划和写作两个阶段
// 4. 处理并打印代理的响应事件
//
// 执行流程：
// a. 初始化链路追踪
// b. 创建顺序代理
// c. 执行查询 "The history of Large Language Models"
// d. 规划子代理（PlanAgent）生成计划
// e. 写作子代理（WriterAgent）撰写报告
// f. 输出最终报告并结束追踪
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

	// 创建顺序代理（ResearchAgent）
	// SequentialAgent 会按顺序将任务依次传递给子代理执行
	a, err := adk.NewSequentialAgent(ctx, &adk.SequentialAgentConfig{
		Name:        "ResearchAgent",
		Description: "A sequential workflow for planning and writing a research report.",
		// 按执行顺序配置子代理：先规划，后写作
		SubAgents: []adk.Agent{subagents.NewPlanAgent(), subagents.NewWriterAgent()},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 定义研究主题查询
	query := "The history of Large Language Models"

	// 开始一个追踪 span，用于记录整个查询过程的执行时间
	ctx, endSpanFn := startSpanFn(ctx, "layered-supervisor", query)

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 启用流式处理，可在此禁用
		Agent:           a,
	})

	// 用于记录最后一条消息，供追踪 span 使用
	var lastMessage adk.Message

	// 执行研究查询
	// 查询会依次经过规划子代理和写作子代理
	iter := runner.Query(ctx, query)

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
