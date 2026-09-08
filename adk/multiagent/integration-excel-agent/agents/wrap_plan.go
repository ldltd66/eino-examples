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
// 本文件实现 write2PlanMDWrapper 代理包装器：
// 在内部代理运行结束（Action.Exit 或流结束）后，将会话中的计划与已执行步骤
// 汇总为完整计划（FullPlan），并写入工作目录下的 plan.md。
// 用于在每轮 planexecute 迭代结束后同步更新计划文档，供用户查看进度。
package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"

	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/generic"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/params"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/utils"
)

// NewWrite2PlanMDWrapper 将 a 包装为带 plan.md 更新能力的代理。
func NewWrite2PlanMDWrapper(a adk.Agent, op commandline.Operator) adk.Agent {
	return &write2PlanMDWrapper{a: a, op: op}
}

// write2PlanMDWrapper 包装代理：透传被包装代理，并在其结束后更新 plan.md。
type write2PlanMDWrapper struct {
	a  adk.Agent
	op commandline.Operator
}

// Name 透传被包装代理的名称。
func (r *write2PlanMDWrapper) Name(ctx context.Context) string {
	return r.a.Name(ctx)
}

// Description 透传被包装代理的描述。
func (r *write2PlanMDWrapper) Description(ctx context.Context) string {
	return r.a.Description(ctx)
}

// Run 运行被包装代理，并在其退出后（正常结束或 Exit 动作）调 write2PlanMD 更新计划文档。
func (r *write2PlanMDWrapper) Run(ctx context.Context, input *adk.AgentInput, options ...adk.AgentRunOption) *adk.AsyncIterator[*adk.AgentEvent] {
	iter := r.a.Run(ctx, input, options...)
	nIter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()

	go func() {
		defer func() {
			if e := recover(); e != nil {
				log.Printf("[write2PlanMDWrapper] exec panic recover:%+v, stack: %s", e, string(debug.Stack()))
			}
			gen.Close()
		}()

		for {
			e, ok := iter.Next()
			if !ok {
				break
			}
			if e.Action != nil && e.Action.Exit {
				err := write2PlanMD(ctx, r.op)
				gen.Send(e)
				if err != nil {
					log.Print("write plan failed", err)
					return
				}
				return
			}
			gen.Send(e)
		}

		err := write2PlanMD(ctx, r.op)
		if err != nil {
			log.Print("write plan failed", err)
			return
		}
	}()

	return nIter
}

// write2PlanMD 读取会话中的计划与已执行步骤，构建完整计划并写入 plan.md。
func write2PlanMD(ctx context.Context, op commandline.Operator) error {
	var executedSteps []planexecute.ExecutedStep
	var plan *generic.Plan
	p, ok := utils.GetSessionValue[*generic.Plan](ctx, planexecute.PlanSessionKey)
	if ok {
		plan = p
	}
	es, ok := utils.GetSessionValue[[]planexecute.ExecutedStep](ctx, planexecute.ExecutedStepsSessionKey)
	if ok {
		executedSteps = es
	}
	wd, ok := params.GetTypedContextParams[string](ctx, params.WorkDirSessionKey)
	if !ok {
		return fmt.Errorf("work dir not found")
	}
	files, err := generic.ListDir(wd)
	if err != nil {
		return err
	}

	plans := buildFullPlans(plan, executedSteps, files)

	err = generic.Write2PlanMD(ctx, op, wd, plans)
	if err != nil {
		return err
	}

	return nil
}

// buildFullPlans 将已执行步骤与剩余计划步骤合并为完整的 FullPlan 列表。
func buildFullPlans(plan *generic.Plan, executedSteps []planexecute.ExecutedStep, files []*generic.SubmitResultFile) []*generic.FullPlan {
	var plans []*generic.FullPlan
	for i, step := range executedSteps {
		var desc string
		s := &generic.Step{}
		err := json.Unmarshal([]byte(step.Step), s)
		if err == nil {
			desc = s.Desc
		}
		plans = append(plans, &generic.FullPlan{
			TaskID: i + 1,
			Status: generic.PlanStatusDone,
			Desc:   desc,
			ExecResult: &generic.SubmitResult{
				IsSuccess: utils.PtrOf(true),
				Result:    step.Result,
				Files:     files,
			},
		})
	}

	if plan != nil {
		for i, step := range plan.Steps {
			plans = append(plans, &generic.FullPlan{
				TaskID: i + len(executedSteps) + 1,
				Status: generic.PlanStatusTodo,
				Desc:   step.Desc,
			})
		}
	}

	return plans
}
