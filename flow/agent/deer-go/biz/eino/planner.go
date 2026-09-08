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

package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/RanFeng/ilog"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/consts"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/infra"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/model"
)

// loadPlannerMsg 加载规划器提示词并格式化为模型消息。
// 与 loadMsg 类似，但若开启了背景调查且调查结果非空，会在用户消息后追加
// "background investigation results" 作为额外的用户消息，供规划器参考。
// 参数:
//   - name: 提示词模板名
//   - opts: 附加参数（本例未用）
//
// 返回值: 格式化后的消息列表、错误
func loadPlannerMsg(ctx context.Context, name string, opts ...any) (output []*schema.Message, err error) {
	err = compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
		sysPrompt, err := infra.GetPromptTemplate(ctx, name)
		if err != nil {
			ilog.EventInfo(ctx, "get prompt template fail")
			return err
		}

		var promptTemp *prompt.DefaultChatTemplate
		if state.EnableBackgroundInvestigation && len(state.BackgroundInvestigationResults) > 0 {
			promptTemp = prompt.FromMessages(schema.Jinja2,
				schema.SystemMessage(sysPrompt),
				schema.MessagesPlaceholder("user_input", true),
				schema.UserMessage(fmt.Sprintf("background investigation results of user query: \n %s", state.BackgroundInvestigationResults)),
			)
		} else {
			promptTemp = prompt.FromMessages(schema.Jinja2,
				schema.SystemMessage(sysPrompt),
				schema.MessagesPlaceholder("user_input", true),
			)
		}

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

// routerPlanner 解析规划器模型输出的 Plan JSON，并决定图下一步走向：
//   - 解析失败：若已迭代过则转入 Reporter（尽力产出结果），否则直接结束
//   - 解析成功：PlanIterations 自增；若 HasEnoughContext 为 true 直接进入 Reporter，
//     否则进入 Human（人机确认节点，等待用户接受或修改计划）
//
// 注意：PlanModel 通过 json_schema ResponseFormat 约束输出结构，这里对 Content
// 直接反序列化为 *model.Plan。
func routerPlanner(ctx context.Context, input *schema.Message, opts ...any) (output string, err error) {
	err = compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
		defer func() {
			output = state.Goto
		}()
		state.Goto = compose.END
		state.CurrentPlan = &model.Plan{}
		// TODO fix 一些 ```
		err = json.Unmarshal([]byte(input.Content), state.CurrentPlan)
		if err != nil {
			ilog.EventInfo(ctx, "gen_plan_fail", "input.Content", input.Content, "err", err)
			if state.PlanIterations > 0 {
				state.Goto = consts.Reporter
				return nil
			}
			return nil
		}
		ilog.EventInfo(ctx, "gen_plan_ok", "plan", state.CurrentPlan)
		state.PlanIterations++
		if state.CurrentPlan.HasEnoughContext {
			state.Goto = consts.Reporter
			return nil
		}

		state.Goto = consts.Human // TODO 改成 human_feedback
		return nil
	})
	return output, nil
}

// NewPlanner 构建"规划器"子图（Planner Agent）：START -> load -> agent（PlanModel）-> router -> END。
// agent 使用受 json_schema 约束的 PlanModel，确保输出可解析为 Plan。
func NewPlanner[I, O any](ctx context.Context) *compose.Graph[I, O] {
	cag := compose.NewGraph[I, O]()

	_ = cag.AddLambdaNode("load", compose.InvokableLambdaWithOption(loadPlannerMsg))
	_ = cag.AddChatModelNode("agent", infra.PlanModel)
	_ = cag.AddLambdaNode("router", compose.InvokableLambdaWithOption(routerPlanner))

	_ = cag.AddEdge(compose.START, "load")
	_ = cag.AddEdge("load", "agent")
	_ = cag.AddEdge("agent", "router")
	_ = cag.AddEdge("router", compose.END)
	return cag
}
