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
// 本文件演示了 eino ADK 的对话历史总结（Summarization）中间件功能，
// 用于解决长对话中上下文长度超限的问题。
//
// 核心场景：
// 代理需要编写一篇关于人工智能历史的超长报告（ReAct 模式）。
// 在此过程中，代理会反复调用工具来扩展内容，导致对话历史不断增长。
// 当对话上下文达到阈值时，总结中间件会自动压缩历史消息，
// 保留关键信息的同时降低 token 占用，使长任务得以持续。
//
// 主要功能：
// 1. 创建带总结中间件的 ChatModelAgent
// 2. 配置总结触发条件（上下文 token 数达到阈值时触发）
// 3. 代理以 ReAct 模式运行，反复调用 repeat_sections 工具积累内容
// 4. 配置最大迭代次数，防止无限循环
//
// 关键配置说明：
// - summaryMaxTokensBefore: 触发总结的上下文 token 阈值（10KB）
// - agentMaxIterations: 代理的最大迭代次数（30 次）
// - summaryUserInstruction: 总结指令，指导模型压缩历史时保留关键信息
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/middlewares/summarization: 总结中间件
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/trace: 链路追踪

package main

import (
	"context"
	"log"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/internal/logs"
)

// 常量定义区
const (
	// summaryMaxTokensBefore 定义触发总结中间件的上下文 token 阈值。
	// 当对话历史的 token 数达到 10KB 时，中间件会对历史消息进行压缩总结。
	summaryMaxTokensBefore = 10 * 1024

	// agentMaxIterations 定义代理的最大迭代次数。
	// 防止 ReAct 模式下的循环无限执行，上限为 30 次。
	agentMaxIterations = 30

	// summaryUserInstruction 定义总结时的用户指令。
	// 指导模型在压缩历史时保留：用户的原始请求、报告结构、
	// 已写入的关键事实、工具调用及结果、剩余任务等关键信息，
	// 同时要求仅输出纯文本，不调用工具。
	summaryUserInstruction = `Summarize the conversation history so the long-form report writer can continue without losing context.
Preserve the user's original request, the report structure, key facts already written, tool calls and tool results, and any remaining work.
Respond with plain text only. Do not call tools.`
)

// main 函数是程序的入口点，演示了带对话历史总结的代理运行。
//
// 功能说明：
// 1. 创建带总结中间件的代理（newAgent）
// 2. 配置可选的 Coze 链路追踪
// 3. 执行超长报告编写任务
// 4. 处理代理的响应事件
//
// 执行流程：
// a. 创建代理
// b. 初始化链路追踪
// c. 要求代理编写 AI 历史的超长报告
// d. 代理以 ReAct 模式运行，反复调用工具积累内容
// e. 上下文超限时，总结中间件自动压缩历史
// f. 输出最终报告并等待追踪数据上传
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建带总结中间件的代理
	a, err := newAgent(ctx)
	if err != nil {
		logs.Fatalf("create agent failed, err=%v", err)
	}

	// 配置可选的 Coze 链路追踪
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx) // 程序结束时关闭追踪

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 启用流式处理，可在此禁用
		Agent:           a,
	})

	// 定义查询：编写 AI 历史的超长报告
	query := `Write a very long report on the history of artificial intelligence.`

	// 开始一个追踪 span
	ctx, endSpanFn := startSpanFn(ctx, "Agent", query)

	// 执行查询
	iter := runner.Query(ctx, query)

	// 用于记录最后一条消息，供追踪使用
	var lastMessage adk.Message
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatal(event.Err)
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

	// 结束追踪 span
	endSpanFn(ctx, lastMessage)

	// 等待所有链路追踪 span 结束
	// 确保追踪数据有足够时间上传到追踪后端
	time.Sleep(10 * time.Second)
}

// newAgent 创建并返回一个带对话历史总结中间件的 ChatModelAgent。
//
// 功能说明：
// 1. 配置总结中间件：设置触发条件（上下文 token 达到阈值时触发）
// 2. 配置回调函数：记录消息压缩前后的数量（仅用于观测，不修改状态）
// 3. 创建 ChatModelAgent：配置 ReAct 模式指令、工具和最大迭代次数
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 配置完成的带总结功能的代理
//   - error: 创建过程中的错误
func newAgent(ctx context.Context) (adk.Agent, error) {
	// 创建总结中间件
	sumMW, err := summarization.New(ctx, &summarization.Config{
		// 用于生成总结的模型
		Model: model.NewChatModel(),
		// 总结时的用户指令
		UserInstruction: summaryUserInstruction,
		// 触发条件：当上下文 token 数达到阈值时自动总结
		Trigger: &summarization.TriggerCondition{
			ContextTokens: summaryMaxTokensBefore,
		},
		// 回调：接收完整的 ChatModelAgentState（包括 Messages），仅用于观测。
		// 注意：在这里修改消息不会更新代理的实际状态。
		Callback: func(ctx context.Context, before, after adk.ChatModelAgentState) error {
			// 记录消息压缩前后的数量
			log.Printf("summarization compressed messages: before=%d after=%d", len(before.Messages), len(after.Messages))
			return nil
		},
	})
	if err != nil {
		return nil, err
	}

	// 创建带总结中间件的 ChatModelAgent
	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "main_agent",
		Description: "A long-form report assistant",
		// 指令：以 ReAct 模式工作，逐步思考，调用工具扩展内容
		// 每次只调用一个工具，通过调用序号跟踪进度
		Instruction: "You are a long-form report writer working in ReAct mode.\n" +
			"Think step by step, call tools to expand content by repeating paragraphs, then synthesize a cohesive response.\n" +
			"One time call one tool, do not call multiple tools in one turn.\n" +
			"Each tool call should indicate the call number. After 20 tool calls, produce a final summary.",
		Model: model.NewChatModel(),
		// 挂载总结中间件到代理上
		Handlers: []adk.ChatModelAgentMiddleware{sumMW},
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 绑定内容积累工具
				Tools: []tool.BaseTool{
					NewRepeatSectionsTool(),
				},
			},
		},
		// 设置最大迭代次数，防止无限循环
		MaxIterations: agentMaxIterations,
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}
