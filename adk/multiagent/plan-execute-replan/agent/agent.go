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
// 本文件为"规划-执行-重规划"示例构建三个子代理：
// 1. NewPlanner：规划者，使用工具调用型 ChatModel 将用户目标拆分为执行计划；
// 2. NewExecutor：执行者，使用 executorPrompt（系统提示词 + 目标/计划/已完成步骤/当前步骤）
//    驱动单步执行，并挂载全部旅行工具（天气/航班/酒店/景点/澄清）；
// 3. NewReplanAgent：重规划者，根据执行结果 + 用户输入决定下一步动作
//    （继续执行/调整计划并填写任务结果/把最终答案回给用户并通过）。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: ADK 代理接口
// - github.com/cloudwego/eino/adk/prebuilt/planexecute: 规划-执行-重规划实现
// - github.com/cloudwego/eino/components/prompt: 提示词模板
// - github.com/cloudwego/eino/compose: 工具节点配置
// - github.com/cloudwego/eino/schema: 消息/系统提示定义
// - github.com/cloudwego/eino-examples/adk/common/model: 统一的 ChatModel 构造
// - github.com/cloudwego/eino-examples/adk/multiagent/plan-execute-replan/tools: 旅行工具集
package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/multiagent/plan-execute-replan/tools"
)

// NewPlanner 创建规划者代理：仅需一个工具调用型 ChatModel，
// 用于把用户目标拆解成具体、可执行的步骤计划。
func NewPlanner(ctx context.Context) (adk.Agent, error) {
	return planexecute.NewPlanner(ctx, &planexecute.PlannerConfig{
		ToolCallingChatModel: model.NewChatModel(),
	})
}

// executorPrompt 执行者提示词模板：
// 系统提示词指导执行者忠于计划、按步骤使用工具、必要时用 ask_for_clarification 澄清；
// 用户消息注入 OBJECTIVE（目标）、plan（计划）、executed_steps（已完成步骤与结果）、
// step（当前要执行的第一步）。
var executorPrompt = prompt.FromMessages(schema.FString,
	schema.SystemMessage(`You are a diligent and meticulous travel research executor, Follow the given plan and execute your tasks carefully and thoroughly.
Execute each planning step by using available tools.
For weather queries, use get_weather tool.
For flight searches, use search_flights tool.
For hotel searches, use search_hotels tool.
For attraction research, use search_attractions tool.
For user's clarification, use ask_for_clarification tool. In summary, repeat the questions and results to confirm with the user, try to avoid disturbing users'
Provide detailed results for each task.
Cloud Call multiple tools to get the final result.`),
	schema.UserMessage(`## OBJECTIVE
{input}
## Given the following plan:
{plan}
## COMPLETED STEPS & RESULTS
{executed_steps}
## Your task is to execute the first step, which is: 
{step}`))

// formatInput 提取最初用户输入消息的文本内容。
func formatInput(in []adk.Message) string {
	return in[0].Content
}

// formatExecutedSteps 把已完成步骤格式化为编号列表
// （"步骤 + 结果"），供执行者提示词使用。
func formatExecutedSteps(in []planexecute.ExecutedStep) string {
	var sb strings.Builder
	for idx, m := range in {
		_, _ = fmt.Fprintf(&sb, "## %d. Step: %v\n  Result: %v\n\n", idx+1, m.Step, m.Result)
	}
	return sb.String()
}

// NewExecutor 创建执行者代理：挂载全部旅行工具，
// 通过 GenInputFn 把 目标/计划/已完成步骤/当前步骤 组装为提示词，
// 一次性执行计划的第一步。
func NewExecutor(ctx context.Context) (adk.Agent, error) {
	// 获取执行者使用的旅行工具
	travelTools, err := tools.GetAllTravelTools(ctx)
	if err != nil {
		return nil, err
	}

	return planexecute.NewExecutor(ctx, &planexecute.ExecutorConfig{
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: travelTools,
			},
		},

		// GenInputFn 基于当前执行上下文生成模型输入消息
		GenInputFn: func(ctx context.Context, in *planexecute.ExecutionContext) ([]adk.Message, error) {
			// 序列化当前计划供模型读取
			planContent, err_ := in.Plan.MarshalJSON()
			if err_ != nil {
				return nil, err_
			}

			// 取出当前要执行的第一步
			firstStep := in.Plan.FirstStep()

			// 格式化执行者提示词
			msgs, err_ := executorPrompt.Format(ctx, map[string]any{
				"input":          formatInput(in.UserInput),
				"plan":           string(planContent),
				"executed_steps": formatExecutedSteps(in.ExecutedSteps),
				"step":           firstStep,
			})
			if err_ != nil {
				return nil, err_
			}

			return msgs, nil
		},
	})
}

// NewReplanAgent 创建重规划者代理：根据已执行步骤的结果与用户输入，
// 决定继续执行、调整计划，或把最终答案回给用户。
func NewReplanAgent(ctx context.Context) (adk.Agent, error) {
	return planexecute.NewReplanner(ctx, &planexecute.ReplannerConfig{
		ChatModel: model.NewChatModel(),
	})
}
