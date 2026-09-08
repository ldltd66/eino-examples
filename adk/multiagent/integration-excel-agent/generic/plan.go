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
// 本文件定义任务计划相关的通用类型与 create_plan 工具描述：
// - Step：计划中的单个步骤（序号 + 描述），自定义反序列化以兼容 instruction 字段；
// - Plan：完整计划（步骤列表），提供 FirstStep、序列化等辅助方法；
// - PlanToolInfo：create_plan 工具的元信息，供规划代理调用以产出结构化执行计划。
package generic

import (
	"encoding/json"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino/schema"
)

// Step 表示计划中的一个步骤，包含序号与行动描述。
type Step struct {
	Index int    `json:"index"`
	Desc  string `json:"desc"`
}

// UnmarshalJSON 反序列化 Step，兼容历史 "instruction" 字段（作为 desc 的兜底）。
func (s *Step) UnmarshalJSON(data []byte) error {
	type Alias struct {
		Index       int    `json:"index"`
		Desc        string `json:"desc"`
		Instruction string `json:"instruction"`
	}
	alias := &Alias{}
	if err := json.Unmarshal(data, alias); err != nil {
		return err
	}
	s.Index = alias.Index
	s.Desc = alias.Desc
	if s.Desc == "" {
		s.Desc = alias.Instruction
	}
	return nil
}

// Plan 表示一个完整的任务计划，包含有序的步骤列表。
type Plan struct {
	Steps []Step `json:"steps"`
}

// FirstStep 返回计划中第一个步骤的 JSON 字符串（无步骤时返回空串）。
func (p *Plan) FirstStep() string {
	if len(p.Steps) == 0 {
		return ""
	}
	stepStr, _ := sonic.MarshalString(p.Steps[0])
	return stepStr
}

// MarshalJSON 序列化 Plan（通过别名避免递归调用）。
func (p *Plan) MarshalJSON() ([]byte, error) {
	type Alias Plan
	return json.Marshal((*Alias)(p))
}

// UnmarshalJSON 反序列化 Plan（通过别名避免递归调用）。
func (p *Plan) UnmarshalJSON(bytes []byte) error {
	type Alias Plan
	a := (*Alias)(p)
	return json.Unmarshal(bytes, a)
}

// PlanToolInfo 描述 create_plan 工具的元信息，供规划代理生成结构化执行计划。
var PlanToolInfo = &schema.ToolInfo{
	Name: "create_plan",
	Desc: "Generates a structured, step-by-step execution plan to solve a given complex task. Each step in the plan must be assigned to a specialized agent and must have a clear, actionable description.",
	ParamsOneOf: schema.NewParamsOneOfByParams(
		map[string]*schema.ParameterInfo{
			"steps": {
				Type: schema.Array,
				ElemInfo: &schema.ParameterInfo{
					Type: schema.Object,
					SubParams: map[string]*schema.ParameterInfo{
						"index": {
							Type:     schema.Integer,
							Desc:     "The sequential number of this step in the overall plan. **Must start from 1 and increment by exactly 1 for each subsequent step.**",
							Required: true,
						},
						"desc": {
							Type:     schema.String,
							Desc:     "A clear, concise, and actionable description of the specific task to be performed in this step. It should be a direct instruction for the assigned agent.",
							Required: true,
						},
					},
				},
				Desc:     "different steps to follow, should be in sorted order",
				Required: true,
			},
		},
	),
}
