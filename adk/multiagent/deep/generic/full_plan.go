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
// 本文件定义"完整计划"（FullPlan）结构及其 Markdown 输出：
// - FullPlan：一条计划步骤，含任务 ID、状态、执行代理名、描述、执行结果；
// - PlanStatus：计划状态枚举（todo/doing/done/failed/skipped）；
// - PlanStatusMapping：状态到中文标签的映射；
// - FullPlan2String：把完整计划列表格式化为 Markdown 任务计划；
// - Write2PlanMD：通过 Operator 将任务计划写入工作目录的 plan.md。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/tool/commandline: Operator 接口
package generic

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/cloudwego/eino-ext/components/tool/commandline"
)

// FullPlan 表示一条计划步骤的完整状态
type FullPlan struct {
	TaskID     int           `json:"task_id,omitempty"`
	Status     PlanStatus    `json:"status,omitempty"`
	AgentName  string        `json:"agent_name,omitempty"`
	Desc       string        `json:"desc,omitempty"`
	ExecResult *SubmitResult `json:"exec_result,omitempty"`
}

// PlanStatus 计划状态类型
type PlanStatus string

const (
	PlanStatusTodo    PlanStatus = "todo"    // 待执行
	PlanStatusDoing   PlanStatus = "doing"   // 执行中
	PlanStatusDone    PlanStatus = "done"    // 已完成
	PlanStatusFailed  PlanStatus = "failed"  // 执行失败
	PlanStatusSkipped PlanStatus = "skipped" // 已跳过
)

// PlanStatusMapping 状态到中文标签的映射
var PlanStatusMapping = map[PlanStatus]string{
	PlanStatusTodo:    "待执行",
	PlanStatusDoing:   "执行中",
	PlanStatusDone:    "已完成",
	PlanStatusFailed:  "执行失败",
	PlanStatusSkipped: "已跳过",
}

// String 返回格式化的步骤摘要（含状态与执行结果）
func (p *FullPlan) String() string {
	status, ok := PlanStatusMapping[p.Status]
	if !ok {
		status = string(p.Status)
	}
	res := fmt.Sprintf("%d. **[%s]** %s", p.TaskID, status, p.Desc)
	if p.ExecResult != nil {
		res += fmt.Sprintf("\n%s", p.ExecResult.String())
	}
	return res
}

// PlanString 返回单条步骤的 Markdown 复选框格式
func (p *FullPlan) PlanString(n int) string {
	if p.Status != PlanStatusDoing && p.Status != PlanStatusTodo {
		return fmt.Sprintf("- [x] %d. %s", n, p.Desc)
	}
	return fmt.Sprintf("- [ ] %d. %s", n, p.Desc)
}

// FullPlan2String 把完整计划列表格式化为 Markdown 任务计划
func FullPlan2String(plan []*FullPlan) string {
	planStr := "### 任务计划\n"
	for i, p := range plan {
		planStr += p.PlanString(i+1) + "\n"
	}
	return planStr
}

// Write2PlanMD 将任务计划写入工作目录的 plan.md 文件
func Write2PlanMD(ctx context.Context, op commandline.Operator, wd string, plan []*FullPlan) error {
	planStr := FullPlan2String(plan)
	filePath := filepath.Join(wd, "plan.md")
	return op.WriteFile(ctx, filePath, planStr)
}
