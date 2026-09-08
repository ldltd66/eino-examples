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
// 本文件构建"规划-执行-重规划（Plan-Execute-Replan）"旅行预订代理体系，
// 演示在 planexecute 框架中加入人工审查（预订航班/酒店前需要用户确认）：
// - rateLimitedModel / getRateLimitDelay / newRateLimitedModel：与 5_supervisor 相同，
//   包装模型以支持调用前限速（通过环境变量 RATE_LIMIT_DELAY_MS 控制）；
// - NewPlanner：规划者，先把目标拆成多步骤计划；
// - NewExecutor：执行者，负责逐条执行计划步骤；executorPrompt 把目标、计划、
//   已完成步骤和当前需执行步骤拼装成提示词；
// - NewReplanner：重规划者，根据已执行情况修订剩余计划；
// - NewTravelPlanningAgent：把三者组装成 planexecute 代理（最多循环 20 次）。
//
// 执行者挂载的旅行工具（见 tools.go）中，book_flight 和 book_hotel 被包装为
// InvokableReviewEditTool，调用时触发人工审查中断（见 main.go）。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/prebuilt/planexecute: 规划-执行-重规划框架
// - github.com/cloudwego/eino/components/model: 模型接口
// - github.com/cloudwego/eino/components/prompt: 提示词模板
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

// NewPlanner 创建 planexecute 的"规划者"代理，负责把用户目标拆解为多步骤计划。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 规划者代理
//   - error: 创建失败的错误
func NewPlanner(ctx context.Context) (adk.Agent, error) {
	return planexecute.NewPlanner(ctx, &planexecute.PlannerConfig{
		ToolCallingChatModel: newRateLimitedModel(),
	})
}

// executorPrompt 定义执行者使用的提示词模板：
// 系统提示说明如何用工具执行每一步（天气 get_weather、订机票 book_flight、
// 订酒店 book_hotel（均需用户审查确认）、景点搜索 search_attractions）；
// 用户消息接收目标、计划、已完成步骤以及当前待执行的步骤。
var executorPrompt = prompt.FromMessages(schema.FString,
	schema.SystemMessage(`You are a diligent travel booking assistant. Follow the given plan and execute your tasks carefully.
Execute each planning step by using available tools.
For weather queries, use get_weather tool.
For flight bookings, use book_flight tool - this will require user review before confirmation.
For hotel bookings, use book_hotel tool - this will require user review before confirmation.
For attraction research, use search_attractions tool.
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

// NewExecutor 创建 planexecute 的"执行者"代理，负责逐条执行计划步骤：
// - 挂载全部旅行工具（其中订机票/订酒店会触发人工审查中断）；
// - GenInputFn 把目标、计划、已完成步骤和当前第一步拼装为提示到 Executor 的消息。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 执行者代理
//   - error: 创建失败的错误
func NewExecutor(ctx context.Context) (adk.Agent, error) {
	// 获取全部旅行工具
	travelTools, err := GetAllTravelTools(ctx)
	if err != nil {
		return nil, err
	}

	return planexecute.NewExecutor(ctx, &planexecute.ExecutorConfig{
		Model: newRateLimitedModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: travelTools,
			},
		},

		// 定制每次执行时发给模型的提示：目标 + 计划 + 已完成步骤 + 当前步骤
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
}

// NewReplanner 创建 planexecute 的"重规划者"代理，根据已执行结果修订剩余计划。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 重规划者代理
//   - error: 创建失败的错误
func NewReplanner(ctx context.Context) (adk.Agent, error) {
	return planexecute.NewReplanner(ctx, &planexecute.ReplannerConfig{
		ChatModel: newRateLimitedModel(),
	})
}

// NewTravelPlanningAgent 组装"旅行规划代理"：规划者 + 执行者 + 重规划者，
// 最多循环 20 轮（规划 -> 执行 -> 重规划 -> 再执行……）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 旅行规划代理
//   - error: 创建失败的错误
func NewTravelPlanningAgent(ctx context.Context) (adk.Agent, error) {
	// 规划者
	planAgent, err := NewPlanner(ctx)
	if err != nil {
		return nil, err
	}

	// 执行者
	executeAgent, err := NewExecutor(ctx)
	if err != nil {
		return nil, err
	}

	// 重规划者
	replanAgent, err := NewReplanner(ctx)
	if err != nil {
		return nil, err
	}

	return planexecute.New(ctx, &planexecute.Config{
		Planner:       planAgent,
		Executor:      executeAgent,
		Replanner:     replanAgent,
		MaxIterations: 20, // 最多 20 次规划-执行循环
	})
}
