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
// 本文件构建"层级监督者（Layered Supervisor）"多代理体系：
// 顶层主管 -> 研究代理 + 数学主管 -> 减法/乘法/除法子代理，形成两级嵌套的监督者：
// - buildSearchAgent：研究代理，search 工具返回固定 GDP 数据；
// - buildSubtractAgent / buildMultiplyAgent / buildDivideAgent：三个专职算术子代理；
// - buildMathAgent：数学主管，自己不实际计算，把运算分派给三个算术子代理，
//   内部又是一个 supervisor；
// - buildSupervisor：顶层主管，把检索分给研究代理、运算分给数学主管，配 Exit 工具。
// 所有代理都配置了 UnknownToolsHandler，未知工具调用不会报错而是返回提示。
// 查询流程示例：顶层主管让研究代理取 GDP 数据，让数学主管把"占比 = 纽约州 GDP / 美国 GDP"
// 分派给除法子代理，再把结果交给乘法子代理乘 1.589。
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

// buildSearchAgent 构建"研究代理"：只处理检索类任务，search 工具返回固定 GDP 数据。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 研究代理
//   - error: 创建失败的错误
func buildSearchAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// search 工具入参
	type searchReq struct {
		Query string `json:"query"`
	}

	// search 工具出参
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

// buildSubtractAgent 构建"减法子代理"：提供 subtract 工具。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 减法子代理
//   - error: 创建失败的错误
func buildSubtractAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// subtract 工具入参
	type subtractReq struct {
		A float64 `json:"a"`
		B float64 `json:"b"`
	}

	// subtract 工具出参
	type subtractResp struct {
		Result float64
	}

	subtract := func(ctx context.Context, req *subtractReq) (*subtractResp, error) {
		return &subtractResp{
			Result: req.A - req.B,
		}, nil
	}

	subtractTool, err := tools.SafeInferTool("subtract", "subtract two numbers", subtract)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "subtract_agent",
		Description: "the agent responsible to do math subtractions",
		Instruction: `
		You are a math subtraction agent.


        INSTRUCTIONS:
        - Assist ONLY with math subtraction-related tasks
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{subtractTool},
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
}

// buildMultiplyAgent 构建"乘法子代理"：提供 multiply 工具。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 乘法子代理
//   - error: 创建失败的错误
func buildMultiplyAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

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

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "multiply_agent",
		Description: "the agent responsible to do math multiplications",
		Instruction: `
		You are a math multiplication agent.


        INSTRUCTIONS:
        - Assist ONLY with math multiplication-related tasks
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{multiplyTool},
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
}

// buildDivideAgent 构建"除法子代理"：提供 divide 工具。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 除法子代理
//   - error: 创建失败的错误
func buildDivideAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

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
		Name:        "divide_agent",
		Description: "the agent responsible to do math division",
		Instruction: `
		You are a math division agent.


        INSTRUCTIONS:
        - Assist ONLY with math division-related tasks
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{divideTool},
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
}

// buildMathAgent 构建"数学主管"：本身也是一个监督者，
// 自己不实际计算，而是把运算分派给减法/乘法/除法三个子代理。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 数学主管
//   - error: 创建失败的错误
func buildMathAgent(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// 三个算术子代理
	sa, err := buildSubtractAgent(ctx)
	if err != nil {
		return nil, err
	}

	ma, err := buildMultiplyAgent(ctx)
	if err != nil {
		return nil, err
	}

	da, err := buildDivideAgent(ctx)
	if err != nil {
		return nil, err
	}

	// 数学主管代理
	mathA, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "math_agent",
		Description: "the agent responsible to do math",
		Instruction: `
		You are a math agent.


        INSTRUCTIONS:
        - Assist ONLY with math-related tasks
        - After you're done with your tasks, respond to the supervisor directly
        - Respond ONLY with the results of your work, do NOT include ANY other text.
		- You are yourself also a supervisor managing three agents:
		- an subtract_agent, a multiply_agent, a divide_agent. Assign math-related tasks to these agents.
		- Assign work to one agent at a time, do not call agents in parallel.
		- Do not do any real math work yourself, always transfer to your sub agents to do actual computation.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	// 组装数学监督者（第二层级）
	return supervisor.New(ctx, &supervisor.Config{
		Supervisor: mathA,
		SubAgents:  []adk.Agent{sa, ma, da},
	})
}

// buildSupervisor 构建顶层"监督者"：把检索分给研究代理、运算分给数学主管，
// 配 Exit 工具结束对话；supervisor.New 把三者组装（第一层级）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 顶层监督者
//   - error: 创建失败的错误
func buildSupervisor(ctx context.Context) (adk.Agent, error) {
	m := model.NewChatModel()

	// 顶层主管代理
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
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 调用未知工具时返回提示
				UnknownToolsHandler: func(ctx context.Context, name, input string) (string, error) {
					return fmt.Sprintf("unknown tool: %s", name), nil
				},
			},
		},
		Exit: &adk.ExitTool{},
	})
	if err != nil {
		return nil, err
	}

	// 研究子代理
	searchAgent, err := buildSearchAgent(ctx)
	if err != nil {
		return nil, err
	}
	// 数学主管（第二层监督者）
	mathAgent, err := buildMathAgent(ctx)
	if err != nil {
		return nil, err
	}

	return supervisor.New(ctx, &supervisor.Config{
		Supervisor: sv,
		SubAgents:  []adk.Agent{searchAgent, mathAgent},
	})
}
