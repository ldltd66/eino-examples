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
// 本文件定义"计划"（Plan）结构与 create_plan 工具描述：
// - Plan：含步骤列表（Steps），每个步骤有索引（Index）和描述（Desc）；
// - FirstStep：返回第一个步骤的 JSON 字符串；
// - PlanToolInfo：create_plan 工具的 schema 信息，供模型生成计划时使用；
//   参数 steps 为数组，每项含 index（从 1 开始递增）和 desc（可执行描述）。
//
// 依赖关系：
// - github.com/bytedance/sonic: 高性能 JSON 序列化
// - github.com/cloudwego/eino/schema: 工具信息定义
package generic

import (
	"encoding/json"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino/schema"
)

// Step 表示计划中的一个步骤
type Step struct {
	Index int    `json:"index"`
	Desc  string `json:"desc"`
}

// Plan 表示一个执行计划，包含有序步骤列表
type Plan struct {
	Steps []Step `json:"steps"`
}

// FirstStep 返回第一个步骤的 JSON 字符串（供提示词注入）。
func (p *Plan) FirstStep() string {
	if len(p.Steps) == 0 {
		return ""
	}
	stepStr, _ := sonic.MarshalString(p.Steps[0])
	return stepStr
}

// MarshalJSON 序列化计划为 JSON（避免递归引用）
func (p *Plan) MarshalJSON() ([]byte, error) {
	type Alias Plan
	return json.Marshal((*Alias)(p))
}

// UnmarshalJSON 从 JSON 反序列化计划（避免递归引用）
func (p *Plan) UnmarshalJSON(bytes []byte) error {
	type Alias Plan
	a := (*Alias)(p)
	return json.Unmarshal(bytes, a)
}

// PlanToolInfo 定义 create_plan 工具的 schema 信息：
// 步骤数组须从 index=1 开始递增，每步含可执行描述。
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
