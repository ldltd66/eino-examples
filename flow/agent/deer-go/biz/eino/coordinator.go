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

// Package eino 封装 Deer-Go 的多 Agent 图编排：各 Agent 子图（coordinator、planner、
// reporter、researcher、coder、background_investigator、research_team、human）以及
// 组装这些子图的 Builder。
package eino

import (
	"context"
	"encoding/json"
	"time"

	"github.com/RanFeng/ilog"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/consts"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/infra"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/model"
)

// loadMsg 从 biz/prompts/<name>.md 加载系统提示词，并用图中当前 State 的数据
// 填充 Jinja2 模板（locale、max_step_num、max_plan_iterations、CURRENT_TIME、
// user_input 等变量），最终格式化为下发模型的消息序列。
// 参数:
//   - name: 提示词模板名
//   - opts: 附加参数（本例未用）
//
// 返回值: 格式化后的消息列表、错误
func loadMsg(ctx context.Context, name string, opts ...any) (output []*schema.Message, err error) {
	err = compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
		sysPrompt, err := infra.GetPromptTemplate(ctx, name)
		if err != nil {
			ilog.EventInfo(ctx, "get prompt template fail")
			return err
		}

		// 系统提示词 + 用户消息占位符
		promptTemp := prompt.FromMessages(schema.Jinja2,
			schema.SystemMessage(sysPrompt),
			schema.MessagesPlaceholder("user_input", true),
		)

		variables := map[string]any{
			"locale":              state.Locale,
			"max_step_num":        state.MaxStepNum,
			"max_plan_iterations": state.MaxPlanIterations,
			"CURRENT_TIME":        time.Now().Format("2006-01-02 15:04:05"),
			"user_input":          state.Messages,
		}
		output, err = promptTemp.Format(ctx, variables)
		return err
	})
	return output, err
}

// router 是协调器 Agent 输出的路由节点：根据模型是否调用 hand_to_planner 工具
// 决定图的下一步走向。
//   - 调用了 hand_to_planner：记录 locale，若开启背景调查则去 BackgroundInvestigator，
//     否则去 Planner
//   - 未调用（模型直接回复）：走向 compose.END
//
// 返回值: 目标节点名（写入 state.Goto）
func router(ctx context.Context, input *schema.Message, opts ...any) (output string, err error) {
	err = compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
		defer func() {
			output = state.Goto
		}()
		state.Goto = compose.END
		if len(input.ToolCalls) > 0 && input.ToolCalls[0].Function.Name == "hand_to_planner" {
			argMap := map[string]string{}
			_ = json.Unmarshal([]byte(input.ToolCalls[0].Function.Arguments), &argMap)
			state.Locale, _ = argMap["locale"]
			if state.EnableBackgroundInvestigation {
				state.Goto = consts.BackgroundInvestigator
			} else {
				state.Goto = consts.Planner
			}
		}
		return nil
	})
	return output, nil
}

// NewCAgent 构建"协调器"子图（Coordinator Agent）：
// START -> load（加载提示词）-> agent（大模型）-> router（路由）-> END，其中
// agent 被绑定了 hand_to_planner 工具，用于将任务移交给规划器。
// 泛型参数 I、O 便于外层图以任意输入/输出类型嵌入使用。
func NewCAgent[I, O any](ctx context.Context) *compose.Graph[I, O] {
	cag := compose.NewGraph[I, O]()

	// hand_to_planner 工具定义：携带任务标题与用户语言 locale 两个必填参数
	hand_to_planner := &schema.ToolInfo{
		Name: "hand_to_planner",
		Desc: "Handoff to planner agent to do plan.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"task_title": {
				Type:     schema.String,
				Desc:     "The title of the task to be handed off.",
				Required: true,
			},
			"locale": {
				Type:     schema.String,
				Desc:     "The user's detected language locale (e.g., en-US, zh-CN).",
				Required: true,
			},
		}),
	}

	coorModel, _ := infra.ChatModel.WithTools([]*schema.ToolInfo{hand_to_planner})

	// 图编排：load -> agent -> router
	_ = cag.AddLambdaNode("load", compose.InvokableLambdaWithOption(loadMsg))
	_ = cag.AddChatModelNode("agent", coorModel)
	_ = cag.AddLambdaNode("router", compose.InvokableLambdaWithOption(router))

	_ = cag.AddEdge(compose.START, "load")
	_ = cag.AddEdge("load", "agent")
	_ = cag.AddEdge("agent", "router")
	_ = cag.AddEdge("router", compose.END)
	return cag
}
