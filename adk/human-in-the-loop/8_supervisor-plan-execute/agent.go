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
// 本文件构建"项目管理监督者（supervisor）+ 规划-执行-重规划（planexecute）"组合体系，
// 演示监督者框架与 planexecute 框架嵌套使用，且预算分配是敏感财务操作需要人工审批：
// - rateLimitedModel / getRateLimitDelay / newRateLimitedModel：可注入调用前限速的模型包装
//   （通过环境变量 RATE_LIMIT_DELAY_MS 控制），与前序示例一致；
// - namedAgent：为 planexecute 生成的代理补充 Name/Description（监督者需要名字来分发任务）；
// - buildResearchAgent：研究子代理，处理快速检索类任务（search_info 工具）；
// - buildProjectExecutionAgent：项目执行子代理，内部为 planexecute 框架
//   （规划 -> 执行 -> 重规划循环）；执行者挂载四个工具，其中 allocate_budget 被包装为
//   InvokableApprovableTool，预算分配时会触发人工审批中断；
// - buildProjectManagerSupervisor：主管代理负责分析请求并分派给研究 / 项目执行子代理，
//   supervisor.New 将三者组装；主管配有 Exit 工具结束对话。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/prebuilt/{planexecute,supervisor}: 两组预置多代理框架
// - github.com/cloudwego/eino/components/{model,prompt}: 模型接口、提示词模板
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 消息类型
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"
	"github.com/cloudwego/eino/adk/prebuilt/supervisor"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	commonModel "github.com/cloudwego/eino-examples/adk/common/model"
)

// rateLimitedModel 包装一个 ToolCallingChatModel，在每次 Generate/Stream 之前
// 固定 sleep delay 时长，模拟模型调用限速（便于观察多轮/并发调用）。
type rateLimitedModel struct {
	m     model.ToolCallingChatModel // 被包装的原始模型
	delay time.Duration              // 每次调用前需要等待的时长
}

// WithTools 透传工具绑定，并保持限速包装。
func (r *rateLimitedModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	newM, err := r.m.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &rateLimitedModel{newM, r.delay}, nil
}

// Generate 在延迟指定时长后生成一次对话回复。
func (r *rateLimitedModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	time.Sleep(r.delay)
	return r.m.Generate(ctx, input, opts...)
}

// Stream 在延迟指定时长后流式生成对话回复。
func (r *rateLimitedModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	time.Sleep(r.delay)
	return r.m.Stream(ctx, input, opts...)
}

// getRateLimitDelay 从环境变量 RATE_LIMIT_DELAY_MS 读取限速延迟（毫秒）。
// 读取失败或未设置时返回 0（不限速）。
func getRateLimitDelay() time.Duration {
	delayMs := os.Getenv("RATE_LIMIT_DELAY_MS")
	if delayMs == "" {
		return 0
	}
	ms, err := strconv.Atoi(delayMs)
	if err != nil {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// newRateLimitedModel 创建一个模型，若设置了限速延迟则返回限速包装模型，否则用普通模型。
func newRateLimitedModel() model.ToolCallingChatModel {
	delay := getRateLimitDelay()
	if delay == 0 {
		return commonModel.NewChatModel()
	}
	return &rateLimitedModel{
		m:     commonModel.NewChatModel(),
		delay: delay,
	}
}

// namedAgent 为已有的可恢复代理附加名称与描述。
// planexecute 生成的代理没有显式名称，而监督者需要按名字把代理暴露为工具，
// 因此这里用包装器补充 Name/Description。
type namedAgent struct {
	adk.ResumableAgent        // 底层代理（planexecute 代理实现该接口）
	name               string // 代理名称
	description        string // 代理描述
}

// Name 返回代理名称。
func (n *namedAgent) Name(_ context.Context) string {
	return n.name
}

// Description 返回代理描述。
func (n *namedAgent) Description(_ context.Context) string {
	return n.description
}

// buildResearchAgent 构建"研究子代理"：使用 search_info 工具进行快速调研。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 研究子代理
//   - error: 创建失败的错误
func buildResearchAgent(ctx context.Context) (adk.Agent, error) {
	m := newRateLimitedModel()

	researchTools, err := GetResearchTools(ctx)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "research_agent",
		Description: "the agent responsible for quick research and information gathering tasks",
		Instruction: `You are a research assistant agent.

INSTRUCTIONS:
- Assist ONLY with research and information gathering tasks
- Use the search_info tool to find relevant information
- Provide concise summaries of your findings
- After you're done with your tasks, respond to the supervisor directly
- Respond ONLY with the results of your research, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: researchTools,
			},
		},
	})
}

// executorPrompt 定义项目执行者使用的提示词模板：
// 系统提示说明各步骤用哪个工具（需求分析 analyze_requirements、设计 create_design、
// 预算 allocate_budget（需审批）、团队 assign_team）；
// 用户消息接收目标、计划、已完成步骤与当前步骤。
var executorPrompt = prompt.FromMessages(schema.FString,
	schema.SystemMessage(`You are a project execution assistant. Follow the given plan and execute your tasks carefully.
Execute each planning step by using available tools.
For requirements analysis, use analyze_requirements tool.
For design creation, use create_design tool.
For budget allocation, use allocate_budget tool - this requires approval as it's a financial operation.
For team assignment, use assign_team tool.
Provide detailed results for each task.`),
	schema.UserMessage(`## OBJECTIVE
{input}
## Given the following plan:
{plan}
## COMPLETED STEPS & RESULTS
{executed_steps}
## Your task is to execute the first step, which is: 
{step}`))

// formatInput 提取用户输入的第一条消息文本作为目标。
func formatInput(in []adk.Message) string {
	return in[0].Content
}

// formatExecutedSteps 把已执行步骤序列化为文本（编号 + 步骤 + 结果）。
func formatExecutedSteps(in []planexecute.ExecutedStep) string {
	var sb strings.Builder
	for idx, m := range in {
		_, _ = fmt.Fprintf(&sb, "## %d. Step: %v\n  Result: %v\n\n", idx+1, m.Step, m.Result)
	}
	return sb.String()
}

// buildProjectExecutionAgent 构建"项目执行子代理"：
// - 内部为 planexecute 框架：规划者拆分步骤 -> 执行者逐条执行（工具含可审批的
//   allocate_budget）-> 重规划者修订剩余计划，最多循环 20 次；
// - 因为监督者需要代理有名称，最后用 namedAgent 包装并赋予名称与描述。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 项目执行子代理
//   - error: 创建失败的错误
func buildProjectExecutionAgent(ctx context.Context) (adk.Agent, error) {
	// 规划者
	planAgent, err := planexecute.NewPlanner(ctx, &planexecute.PlannerConfig{
		ToolCallingChatModel: newRateLimitedModel(),
	})
	if err != nil {
		return nil, err
	}

	// 项目执行工具（需求分析、设计、预算、团队）
	projectTools, err := GetProjectExecutionTools(ctx)
	if err != nil {
		return nil, err
	}

	// 执行者：逐条执行计划步骤
	executeAgent, err := planexecute.NewExecutor(ctx, &planexecute.ExecutorConfig{
		Model: newRateLimitedModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: projectTools,
			},
		},
		// 定制发给模型的提示：目标 + 计划 + 已完成步骤 + 当前步骤
		GenInputFn: func(ctx context.Context, in *planexecute.ExecutionContext) ([]adk.Message, error) {
			// 计划序列化为 JSON
			planContent, err_ := in.Plan.MarshalJSON()
			if err_ != nil {
				return nil, err_
			}

			// 取第一个待执行步骤
			firstStep := in.Plan.FirstStep()

			msgs, err_ := executorPrompt.Format(ctx, map[string]any{
				"input":          formatInput(in.UserInput),             // 目标
				"plan":           string(planContent),                   // 计划
				"executed_steps": formatExecutedSteps(in.ExecutedSteps), // 已完成步骤
				"step":           firstStep,                             // 当前步骤
			})
			if err_ != nil {
				return nil, err_
			}

			return msgs, nil
		},
	})
	if err != nil {
		return nil, err
	}

	// 重规划者
	replanAgent, err := planexecute.NewReplanner(ctx, &planexecute.ReplannerConfig{
		ChatModel: newRateLimitedModel(),
	})
	if err != nil {
		return nil, err
	}

	// 组装 planexecute 代理
	agent, err := planexecute.New(ctx, &planexecute.Config{
		Planner:       planAgent,
		Executor:      executeAgent,
		Replanner:     replanAgent,
		MaxIterations: 20,
	})
	if err != nil {
		return nil, err
	}

	// 用 namedAgent 包装，使监督者能够识别并分派该代理
	return &namedAgent{
		ResumableAgent: agent,
		name:           "project_execution_agent",
		description:    "the agent responsible for complex project execution tasks that require planning, including requirements analysis, design creation, budget allocation, and team assignment",
	}, nil
}

// buildProjectManagerSupervisor 构建"项目管理监督者"：
// 主管代理解析用户请求并把任务分派给研究 / 项目执行子代理（一次一个、不并行），
// 汇总结果后可用 Exit 工具结束；supervisor.New 把三者组装为监督者代理。
// 其中预算分配由项目执行子代理触发人工审批（见 main.go）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 项目管理监督者
//   - error: 创建失败的错误
func buildProjectManagerSupervisor(ctx context.Context) (adk.Agent, error) {
	m := newRateLimitedModel()

	// 主管代理
	sv, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "project_manager",
		Description: "the supervisor agent responsible for coordinating project management tasks",
		Instruction: `You are a project manager supervisor managing two agents:

- a research_agent: Assign quick research and information gathering tasks to this agent (market research, technology trends, competitor analysis)
- a project_execution_agent: Assign complex project execution tasks to this agent (project setup, requirements analysis, design creation, budget allocation, team assignment)

INSTRUCTIONS:
- Analyze the user's request and delegate to the appropriate agent
- For simple research queries, use research_agent
- For complex project tasks that require multiple steps (like setting up a new project), use project_execution_agent
- The project_execution_agent will create a plan and execute it step by step
- Budget allocation requires user approval - the project_execution_agent will handle this
- Assign work to one agent at a time, do not call agents in parallel
- Do not do any work yourself - always delegate to the appropriate agent
- After all tasks are complete, summarize the results for the user`,
		Model: m,
		Exit:  &adk.ExitTool{}, // 主管可主动结束对话
	})
	if err != nil {
		return nil, err
	}

	// 研究子代理
	researchAgent, err := buildResearchAgent(ctx)
	if err != nil {
		return nil, err
	}

	// 项目执行子代理（内部 planexecute 框架）
	projectExecutionAgent, err := buildProjectExecutionAgent(ctx)
	if err != nil {
		return nil, err
	}

	// 组装监督者
	return supervisor.New(ctx, &supervisor.Config{
		Supervisor: sv,
		SubAgents:  []adk.Agent{researchAgent, projectExecutionAgent},
	})
}
