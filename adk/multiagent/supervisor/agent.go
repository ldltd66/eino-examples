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
// 本文件构建"监督者（Supervisor）"多代理体系：主管 + 两个专职子代理：
// - buildSearchAgent：研究代理，用 search 工具（返回预置的 GDP 数据）检索信息，
//   明确不做数学运算；
// - buildMathAgent：数学代理，提供 add / multiply / divide 三个算术工具；
// - buildSupervisor：主管代理，按任务类型把工作分派给研究/数学代理，配 Exit 工具；
//   supervisor.New 把主管与两个子代理组装成监督者。
// 两个子代理都配置了 UnknownToolsHandler，调用未知工具时返回提示而非报错。
// 问题"纽约州占美国 GDP 的比例"由主管拆分：研究代理取数、数学代理算除法与百分比。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（ChatModelAgent、ExitTool）
// - github.com/cloudwego/eino/adk/prebuilt/supervisor: 监督者框架
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/flow/agent/multiagent/plan_execute/tools: 安全推断工具
package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/supervisor"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/flow/agent/multiagent/plan_execute/tools"
)

// buildSearchAgent 构建"研究代理"：只处理检索类任务，不做数学；
// search 工具返回固定的 GDP 数据。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 研究代理
//   - error: 创建失败的错误
func buildSearchAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// search 工具入参：查询串
	type searchReq struct {
		Query string `json:"query"`
	}

	// search 工具出参：结果文本
	type searchResp struct {
		Result string `json:"result"`
	}

	// 模拟互联网检索：返回预置的 2024 年 GDP 数据
	search := func(ctx context.Context, req *searchReq) (*searchResp, error) {
		return &searchResp{
			Result: "In 2024, the US GDP was $29.18 trillion and New York State's GDP was $2.297 trillion",
		}, nil
	}

	searchTool, err := tools.SafeInferTool("search", "search the internet for info", search)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "research_agent",
		Description: "the agent responsible to search the internet for info",
		Instruction: `
		You are a research agent.


        INSTRUCTIONS:
        - Assist ONLY with research-related tasks, DO NOT do any math
        - DO NOT estimate any numbers.
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{searchTool},
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
}

// buildMathAgent 构建"数学代理"：提供 add / multiply / divide 三个算术工具，
// 只处理数学运算。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 数学代理
//   - error: 创建失败的错误
func buildMathAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// add 工具入参
	type addReq struct {
		A float64 `json:"a"`
		B float64 `json:"b"`
	}

	// add 工具出参
	type addResp struct {
		Result float64
	}

	add := func(ctx context.Context, req *addReq) (*addResp, error) {
		return &addResp{
			Result: req.A + req.B,
		}, nil
	}

	addTool, err := tools.SafeInferTool("add", "add two numbers", add)
	if err != nil {
		return nil, err
	}

	// multiply 工具入参
	type multiplyReq struct {
		A float64 `json:"a"`
		B float64 `json:"b"`
	}

	// multiply 工具出参
	type multiplyResp struct {
		Result float64
	}

	multiply := func(ctx context.Context, req *multiplyReq) (*multiplyResp, error) {
		return &multiplyResp{
			Result: req.A * req.B,
		}, nil
	}

	multiplyTool, err := tools.SafeInferTool("multiply", "multiply two numbers", multiply)
	if err != nil {
		return nil, err
	}

	// divide 工具入参
	type divideReq struct {
		A float64 `json:"a"`
		B float64 `json:"b"`
	}

	// divide 工具出参
	type divideResp struct {
		Result float64
	}

	divide := func(ctx context.Context, req *divideReq) (*divideResp, error) {
		return &divideResp{
			Result: req.A / req.B,
		}, nil
	}

	divideTool, err := tools.SafeInferTool("divide", "divide two numbers", divide)
	if err != nil {
		return nil, err
	}
	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "math_agent",
		Description: "the agent responsible to do math",
		Instruction: `
		You are a math agent.


        INSTRUCTIONS:
        - Assist ONLY with math-related tasks
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{addTool, multiplyTool, divideTool},
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
}

// buildSupervisor 构建"监督者"：主管代理把任务分派给研究/数学子代理
// （一次一个、不并行），并配 Exit 工具结束对话；supervisor.New 把三者组装。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 监督者
//   - error: 创建失败的错误
func buildSupervisor(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// 主管代理
	sv, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "supervisor",
		Description: "the agent responsible to supervise tasks",
		Instruction: `
		You are a supervisor managing two agents:

        - a research agent. Assign research-related tasks to this agent
        - a math agent. Assign math-related tasks to this agent
        Assign work to one agent at a time, do not call agents in parallel.
        Do not do any work yourself.`,
		Model: m,
		Exit:  &adk.ExitTool{},
	})
	if err != nil {
		return nil, err
	}

	// 研究子代理
	searchAgent, err := buildSearchAgent(ctx)
	if err != nil {
		return nil, err
	}
	// 数学子代理
	mathAgent, err := buildMathAgent(ctx)
	if err != nil {
		return nil, err
	}

	return supervisor.New(ctx, &supervisor.Config{
		Supervisor: sv,
		SubAgents:  []adk.Agent{searchAgent, mathAgent},
	})
}
