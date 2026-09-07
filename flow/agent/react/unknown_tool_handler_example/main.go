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

// Package main 演示了 ReAct Agent 的 UnknownToolsHandler 功能。
// 当大模型调用了 Agent 未注册的工具（即"幻觉"工具）时，
// UnknownToolsHandler 会被触发，用于优雅地处理这种异常情况，
// 而不是直接导致 Agent 运行失败。
//
// 本示例流程：
// 1. 使用一个 mock 大模型，第一轮故意让模型调用不存在的工具 "sumx"
// 2. UnknownToolsHandler 拦截该调用，回复"这是不存在的工具"
// 3. mock 模型第二轮调用正确的工具 "sum"
// 4. 最终模型给出计算结果
package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"

	extools "github.com/cloudwego/eino-examples/flow/agent/react/unknown_tool_handler_example/tools"
)

func main() {
	ctx := context.Background()

	// 定义未知工具处理器：
	// 当模型调用了未知工具时，返回一条引导信息，让模型改用正确的工具名重试。
	// 参数:
	//   - name: 未知工具的名称
	//   - input: 传入该工具的参数
	// 返回值:
	//   - string: 返回给模型的提示信息
	//   - error: 错误信息
	unknown := func(ctx context.Context, name, input string) (string, error) {
		return fmt.Sprintf("unknown tool: %s; you made it up, try again with the correct tool name", name), nil
	}

	// 创建 ReAct Agent，核心配置：
	// - ToolCallingModel: 使用 mock 模型模拟多轮交互
	// - ToolsConfig.Tools: 仅注册一个合法的 sum 工具
	// - ToolsConfig.UnknownToolsHandler: 注册未知工具处理器
	rAgent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: &mockToolCallingModel{},
		ToolsConfig: compose.ToolsNodeConfig{
			Tools:               []tool.BaseTool{extools.SumToolFn()},
			UnknownToolsHandler: unknown,
		},
	})
	if err != nil {
		panic(err)
	}

	// 以非流式方式调用 Agent，并注入简单的日志回调
	msg, err := rAgent.Generate(ctx, []*schema.Message{{Role: schema.User, Content: "Add 1 and 2"}}, agent.WithComposeOptions(compose.WithCallbacks(&simpleLogger{})))
	if err != nil {
		panic(err)
	}
	fmt.Println(msg.String())
}

// mockToolCallingModel 是一个用于测试的模拟大模型。
// 它按照预先设定的脚本来"表演"多轮对话：
//   - 第 0 步：调用不存在的工具 "sumx"
//   - 第 1 步：调用正确的工具 "sum"
//   - 之后：直接返回最终答案 "3"
type mockToolCallingModel struct{ step int } // step 记录当前对话轮数

// Generate 根据当前 step 返回预设的输出。
// 参数:
//   - ctx: 上下文
//   - input: 输入消息列表
//   - opts: 模型调用选项
//
// 返回值:
//   - *schema.Message: 模型生成的回复
//   - error: 错误信息
func (m *mockToolCallingModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	switch m.step {
	case 0:
		// 第 0 轮：调用不存在的工具 sumx，用于触发 UnknownToolsHandler
		m.step++
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "1", Function: schema.FunctionCall{Name: "sumx", Arguments: "{\"a\":1,\"b\":2}"}}}}, nil
	case 1:
		// 第 1 轮：调用正确的工具 sum
		m.step++
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "2", Function: schema.FunctionCall{Name: "sum", Arguments: "{\"a\":1,\"b\":2}"}}}}, nil
	default:
		// 最终：返回计算结果
		return &schema.Message{Role: schema.Assistant, Content: "3"}, nil
	}
}

// Stream 方法在本 mock 模型中不支持，返回错误提示。
func (m *mockToolCallingModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, fmt.Errorf("not supported")
}

// WithTools 绑定工具信息。mock 模型直接返回自身，即忽略工具的绑定。
// 参数:
//   - tools: 工具信息列表
//
// 返回值:
//   - model.ToolCallingChatModel: 返回自身
//   - error: 错误信息
func (m *mockToolCallingModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

// simpleLogger 是一个简单的回调处理器，用于打印节点输出。
type simpleLogger struct{ callbacks.HandlerBuilder }

// OnStart 节点开始时不做任何处理。
func (l *simpleLogger) OnStart(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
	return ctx
}

// OnEnd 节点结束时打印输出结果。
func (l *simpleLogger) OnEnd(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
	fmt.Println(output)
	return ctx
}

// OnEndWithStreamOutput 节点流式输出结束时直接关闭输出流。
func (l *simpleLogger) OnEndWithStreamOutput(ctx context.Context, info *callbacks.RunInfo, output *schema.StreamReader[callbacks.CallbackOutput]) context.Context {
	output.Close()
	return ctx
}

// OnStartWithStreamInput 节点流式输入开始时直接关闭输入流。
func (l *simpleLogger) OnStartWithStreamInput(ctx context.Context, info *callbacks.RunInfo, input *schema.StreamReader[callbacks.CallbackInput]) context.Context {
	input.Close()
	return ctx
}

// OnError 节点出错时打印错误信息。
func (l *simpleLogger) OnError(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
	fmt.Println(err)
	return ctx
}
