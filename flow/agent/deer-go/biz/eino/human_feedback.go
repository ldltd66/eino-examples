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

	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/consts"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/model"
)

// routerHuman 是人机确认节点：根据用户反馈决定走向。
//   - AutoAcceptedPlan 为 true：自动放行，走向 ResearchTeam
//   - 用户反馈 accepted：接受计划，走向 ResearchTeam 开始执行
//   - 用户反馈 edit_plan：修改计划，回到 Planner 重新规划
//   - 其它情况（无反馈）：返回 compose.InterruptAndRerun，中断图运行并等待
//     前端在下次请求中携带反馈后恢复执行（配合 Checkpoint 使用）
//
// 注意：Goto 会在 defer 中返回并在返回前清空 InterruptFeedback。
func routerHuman(ctx context.Context, input string, opts ...any) (output string, err error) {
	err = compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
		defer func() {
			output = state.Goto
			state.InterruptFeedback = ""
		}()
		state.Goto = consts.ResearchTeam
		if !state.AutoAcceptedPlan {
			switch state.InterruptFeedback {
			case consts.AcceptPlan:
				return nil
			case consts.EditPlan:
				state.Goto = consts.Planner
				return nil
			default:
				return compose.InterruptAndRerun
			}
		}
		state.Goto = consts.ResearchTeam
		return nil
	})
	return output, err
}

// NewHumanNode 构建"人机反馈"子图：START -> router -> END。
// 当需要用户确认计划时，图在此节点中断，等待用户从中断选项中选择后恢复。
func NewHumanNode[I, O any](ctx context.Context) *compose.Graph[I, O] {
	cag := compose.NewGraph[I, O]()
	_ = cag.AddLambdaNode("router", compose.InvokableLambdaWithOption(routerHuman))

	_ = cag.AddEdge(compose.START, "router")
	_ = cag.AddEdge("router", compose.END)

	return cag
}
