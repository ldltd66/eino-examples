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
// 本文件实现了"审查编辑包装器"（InvokableReviewEditTool），
// 为工具调用增加"人工审查与编辑"（Human-in-the-Loop）步骤。
// 与审批包装器不同，该包装器除了允许用户批准或拒绝外，
// 还允许用户直接编辑工具的调用参数。
//
// 工作流程：
// 1. 代理要调用工具时，先经过本包装器
// 2. 包装器触发中断，向用户展示工具名称和 JSON 参数
// 3. 用户可以选择以下三种操作之一：
//    a. "no need to edit"：无需修改，直接用原参数执行
//    b. 提供编辑后的 JSON 参数：用新参数执行工具
//    c. 回复 "N"：拒绝工具调用（可附原因）
// 4. 对话恢复后，包装器根据用户的审查结果执行相应分支
//
// 关键机制：
// - StatefulInterrupt: 触发携带状态的中断
// - GetResumeContext: 获取用户恢复时的审查结果（ReviewEditResult）
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口（中断机制）
// - github.com/cloudwego/eino/schema: 模式（类型注册）

package tool

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// ReviewEditInfo 是向用户展示的审查编辑信息。
// 包含工具名称、原始参数以及用户在恢复时填写的审查结果。
type ReviewEditInfo struct {
	ToolName        string            // 待审查的工具名称
	ArgumentsInJSON string            // 工具的 JSON 格式参数
	ReviewResult    *ReviewEditResult // 用户的审查结果
}

// ReviewEditResult 是用户审查的结果。
// 用户通过恢复对话（Resume）时提供，包含三种选择：
// 1. 提供编辑后的参数（EditedArgumentsInJSON）
// 2. 无需编辑（NoNeedToEdit = true）
// 3. 拒绝调用（Disapproved = true，可选附带原因）
type ReviewEditResult struct {
	EditedArgumentsInJSON *string // 用户编辑后的参数（JSON 格式）
	NoNeedToEdit          bool    // 无需编辑，直接使用原参数
	Disapproved           bool    // 是否拒绝工具调用
	DisapproveReason      *string // 拒绝的原因（可选）
}

// String 将审查信息格式化为向用户展示的文本。
// 展示工具名称、原始参数，并说明用户可采取的操作。
func (re *ReviewEditInfo) String() string {
	return fmt.Sprintf("Tool '%s' is about to be called with the following arguments:\n`\n%s\n`\n\n"+
		"Please review and either provide edited arguments in JSON format, "+
		"reply with 'no need to edit', or reply with 'N' to disapprove the tool call.",
		re.ToolName, re.ArgumentsInJSON)
}

// init 在包初始化时注册审查信息类型。
// 注册后该类型可以通过中断机制跨会话传递和序列化。
func init() {
	schema.Register[*ReviewEditInfo]()
}

// InvokableReviewEditTool 是带审查编辑功能的工具包装器。
// 嵌入原始工具，在执行前强制进行人工审查与编辑流程。
type InvokableReviewEditTool struct {
	tool.InvokableTool // 嵌入原始工具
}

// Info 返回被包装工具的元信息。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - *schema.ToolInfo: 工具信息
//   - error: 错误信息
func (i InvokableReviewEditTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	// 委托给原始工具的 Info 方法
	return i.InvokableTool.Info(ctx)
}

// InvokableRun 覆盖原始工具调用逻辑，在真正执行前加入审查编辑流程。
//
// 功能说明：
// 调用流程分五种情况：
// 1. 首次调用（未中断）：触发中断，向用户展示工具调用信息
// 2. 恢复调用但目标是其他工具：重新触发中断
// 3. 恢复且用户批准：用原始参数执行工具
// 4. 恢复且拒绝：返回拒绝信息
// 5. 恢复且编辑了参数：用编辑后的参数执行工具
//
// 参数：
//   - ctx: 上下文（包含中断和恢复状态）
//   - argumentsInJSON: 工具的 JSON 格式参数
//   - opts: 工具选项
//
// 返回值：
//   - string: 工具执行结果或审查结果信息
//   - error: 错误信息
func (i InvokableReviewEditTool) InvokableRun(ctx context.Context, argumentsInJSON string,
	opts ...tool.Option,
) (string, error) {
	// 获取工具的元信息
	toolInfo, err := i.Info(ctx)
	if err != nil {
		return "", err
	}

	// 判断是否曾经中断过，获取中断前保存的参数
	wasInterrupted, _, storedArguments := tool.GetInterruptState[string](ctx)
	if !wasInterrupted {
		// 首次调用：触发审查中断，向用户展示工具信息和参数
		return "", tool.StatefulInterrupt(ctx, &ReviewEditInfo{
			ToolName:        toolInfo.Name,   // 工具名称
			ArgumentsInJSON: argumentsInJSON, // 模型生成的参数
		}, argumentsInJSON) // 保存参数作为中断状态
	}

	// 已中断：检查恢复目标是否是本工具
	isResumeTarget, hasData, data := tool.GetResumeContext[*ReviewEditInfo](ctx)
	if !isResumeTarget {
		// 恢复目标是其他工具：重新触发中断，使用中断前保存的参数
		return "", tool.StatefulInterrupt(ctx, &ReviewEditInfo{
			ToolName:        toolInfo.Name,
			ArgumentsInJSON: storedArguments,
		}, storedArguments)
	}

	// 恢复目标是本工具，但缺少审查数据
	if !hasData || data.ReviewResult == nil {
		return "", fmt.Errorf("tool '%s' resumed with no review data", toolInfo.Name)
	}

	// 获取用户的审查结果
	result := data.ReviewResult

	// 场景一：用户拒绝工具调用
	if result.Disapproved {
		if result.DisapproveReason != nil {
			// 返回带原因的拒绝信息
			return fmt.Sprintf("tool '%s' disapproved, reason: %s", toolInfo.Name, *result.DisapproveReason), nil
		}
		// 返回无原因的拒绝信息
		return fmt.Sprintf("tool '%s' disapproved", toolInfo.Name), nil
	}

	// 场景二：用户确认无需编辑，用原始参数执行工具
	if result.NoNeedToEdit {
		return i.InvokableTool.InvokableRun(ctx, storedArguments, opts...)
	}

	// 场景三：用户编辑了参数，使用编辑后的参数执行工具
	if result.EditedArgumentsInJSON != nil {
		// 使用用户编辑后的参数调用原始工具
		res, err := i.InvokableTool.InvokableRun(ctx, *result.EditedArgumentsInJSON, opts...)
		if err != nil {
			return "", err
		}
		// 返回包含编辑说明和执行结果的信息
		return fmt.Sprintf("after presenting the tool call info to the user, the user explilcitly changed tool call arguments to %s. Tool called, final result: %s",
			*result.EditedArgumentsInJSON, res), nil
	}

	// 无效的审查结果
	return "", fmt.Errorf("invalid review result for tool '%s'", toolInfo.Name)
}
