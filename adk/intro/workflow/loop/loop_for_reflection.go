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
// 本文件演示了 eino ADK 的循环工作流（Loop Workflow）功能，
// 具体实现的是经典的"思考-反思"（Reflection）模式。
// 循环代理会在主代理（MainAgent）和批判代理（CritiqueAgent）之间
// 反复迭代执行，主代理生成答案，批判代理审查并给出改进建议，
// 直到达到最大迭代次数或答案足够优秀为止。
//
// 主要功能：
// 1. 创建一个循环代理（reflection_agent），包含主代理和批判代理
// 2. 主代理首次生成答案
// 3. 批判代理审查答案并提出改进意见
// 4. 主代理根据反馈重新生成答案，循环往复
// 5. 达到最大迭代次数（5次）后停止
//
// 执行流程：
// a. 用户查询传入循环代理
// b. 主代理（MainAgent）生成初始回答
// c. 批判代理（CritiqueAgent）评审并给出建议
// d. 主代理根据建议改进回答
// e. 重复 b-d 直到达到最大迭代次数
//
// 关键特性：
// - MaxIterations: 最大迭代次数限制，防止无限循环
// - 任务解决质量随迭代次数提升
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印工具
// - github.com/cloudwego/eino-examples/adk/common/trace: 链路追踪工具
// - github.com/cloudwego/eino-examples/adk/intro/workflow/loop/subagents: 子代理定义

package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/adk/intro/workflow/loop/subagents"
)

// main 函数是程序的入口点，演示了循环工作流的用法。
//
// 功能说明：
// 1. 配置可选的 Coze 链路追踪回调
// 2. 创建循环代理（reflection_agent），采用"思考-反思"模式
// 3. 执行多模态嵌入模型介绍查询
// 4. 通过主代理和批判代理的迭代改进生成高质量答案
//
// 执行流程：
// a. 初始化链路追踪
// b. 创建循环代理，设置最大迭代次数为 5
// c. 执行查询
// d. 主代理和批判代理反复迭代优化答案
// e. 输出最终答案并结束追踪
// f. 等待 20 秒，确保链路追踪数据上传完成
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

	// 创建循环代理（reflection_agent）
	// LoopAgent 会在主代理和批判代理之间反复迭代执行
	a, err := adk.NewLoopAgent(ctx, &adk.LoopAgentConfig{
		Name:        "reflection_agent",
		Description: "Reflection agent with main and critique agent for iterative task solving.",
		// 配置主代理和批判代理
		// 主代理负责生成答案，批判代理负责审查和改进
		SubAgents:     []adk.Agent{subagents.NewMainAgent(), subagents.NewCritiqueAgent()},
		MaxIterations: 5, // 最大迭代次数为 5，防止无限循环
	})
	if err != nil {
		log.Fatal(err)
	}

	// 定义查询内容
	query := "briefly introduce what a multimodal embedding model is."

	// 开始一个追踪 span，用于记录整个查询过程的执行时间
	ctx, endSpanFn := startSpanFn(ctx, "ReflectionAgents", query)

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 启用流式处理，可在此禁用
		Agent:           a,
	})

	// 执行查询
	// 循环代理会反复迭代，逐步优化答案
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

		// 打印每轮迭代的事件信息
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

	// 等待 20 秒
	// 目的是确保链路追踪数据有足够的时间上传到追踪后端
	time.Sleep(20 * time.Second)
}
