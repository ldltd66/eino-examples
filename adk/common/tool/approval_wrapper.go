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
// 本文件实现了"审批包装器"（InvokableApprovableTool），
// 为普通工具增加"人工审批"（Human-in-the-Loop）功能，
// 用于在工具执行前需要用户人工确认的场景。
//
// 工作流程：
// 1. 代理要调用某个工具时，先经过本包装器
// 2. 包装器触发一个状态化中断（StatefulInterrupt），将工具信息和
//    参数呈现给用户，要求用户用 Y/N 批准或拒绝
// 3. 用户审批后，对话恢复（Resume），包装器读取审批结果
// 4. 审批通过：继续执行原始工具
// 5. 审批拒绝：返回拒绝信息（可选包含拒绝原因）
//
// 关键机制：
// - StatefulInterrupt: 触发可携带状态的中断，状态中包含工具参数
// - GetInterruptState: 判断是否发生过中断，并恢复中断前保存的状态
// - GetResumeContext: 获取用户恢复对话时提供的审批结果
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

// ApprovalInfo 定义审批中断时向用户展示的信息。
// 该结构实现了 fmt.Stringer 接口，可以生成向用户展示的文本。
type ApprovalInfo struct {
	ToolName        string // 待审批的工具名称
	ArgumentsInJSON string // 工具的 JSON 格式参数
}

// ApprovalResult 定义用户审批的结果。
// 通过 Runner.Resume 传递给包装器。
type ApprovalResult struct {
	Approved         bool    // 是否批准
	DisapproveReason *string // 拒绝时的原因（可选）
}

// String 将审批信息格式化为向用户展示的文本。
// 提示用户工具名称、参数，并请求用 Y/N 回答。
func (ai *ApprovalInfo) String() string {
	return fmt.Sprintf("tool '%s' interrupted with arguments '%s', waiting for your approval, "+
		"please answer with Y/N",
		ai.ToolName, ai.ArgumentsInJSON)
}

// init 在包初始化时注册审批信息类型。
// 注册后该类型可以通过中断机制在不同会话间传递和序列化。
func init() {
	schema.Register[*ApprovalInfo]()
}

// InvokableApprovableTool 是带审批功能的工具包装器。
// 它嵌入一个原始工具，在执行前强制进行用户审批流程。
type InvokableApprovableTool struct {
	tool.InvokableTool // 嵌入原始工具
}

// Info 返回被包装工具的元信息。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - *schema.ToolInfo: 工具信息（名称、描述、参数结构等）
//   - error: 错误信息
func (i InvokableApprovableTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	// 委托给原始工具的 Info 方法
	return i.InvokableTool.Info(ctx)
}

// InvokableRun 覆盖原始工具的调用逻辑，在真正执行前加入审批流程。
//
// 功能说明：
// 调用流程分为三种情况：
// 1. 首次调用（未中断）：触发中断，向用户展示待审批的工具调用信息
// 2. 恢复调用且目标是本工具：读取用户审批结果，决定批准执行还是拒绝
// 3. 恢复调用但目标是其他工具：再次触发中断，将用户输入传回给模型
//
// 参数：
//   - ctx: 上下文（包含中断和恢复的状态信息）
//   - argumentsInJSON: 工具的 JSON 格式参数
//   - opts: 工具选项
//
// 返回值：
//   - string: 工具执行结果或审批结果信息
//   - error: 错误信息（如恢复时数据不合法）
func (i InvokableApprovableTool) InvokableRun(ctx context.Context, argumentsInJSON string,
	opts ...tool.Option,
) (string, error) {
	// 获取工具的元信息（用于展示工具名称）
	toolInfo, err := i.Info(ctx)
	if err != nil {
		return "", err
	}

	// 判断是否曾经中断过
	// storedArguments 保存了中断前模型的原始工具参数
	wasInterrupted, _, storedArguments := tool.GetInterruptState[string](ctx)
	if !wasInterrupted {
		// 首次调用（未中断）：
		// 触发状态化中断，向用户展示工具信息和参数
		return "", tool.StatefulInterrupt(ctx, &ApprovalInfo{
			ToolName:        toolInfo.Name,   // 工具名称
			ArgumentsInJSON: argumentsInJSON, // 工具参数
		}, argumentsInJSON) // 保存参数作为中断状态，供恢复后使用
	}

	// 已经中断过：检查恢复的目标是否是本工具
	isResumeTarget, hasData, data := tool.GetResumeContext[*ApprovalResult](ctx)
	if isResumeTarget && hasData {
		// 用户恢复对话且携带了审批结果
		if data.Approved {
			// 审批通过：使用中断前保存的参数执行原始工具
			return i.InvokableTool.InvokableRun(ctx, storedArguments, opts...)
		}

		// 审批拒绝
		if data.DisapproveReason != nil {
			// 返回带原因的拒绝信息
			return fmt.Sprintf("tool '%s' disapproved, reason: %s", toolInfo.Name, *data.DisapproveReason), nil
		}

		// 返回无原因的拒绝信息
		return fmt.Sprintf("tool '%s' disapproved", toolInfo.Name), nil
	}

	// 恢复目标不是本工具：
	// 说明用户想要继续与其他工具交互，需要再次触发中断
	isResumeTarget, _, _ = tool.GetResumeContext[any](ctx)
	if !isResumeTarget {
		// 重新触发中断，将中断前保存的参数传回
		return "", tool.StatefulInterrupt(ctx, &ApprovalInfo{
			ToolName:        toolInfo.Name,
			ArgumentsInJSON: storedArguments, // 使用中断前保存的参数
		}, storedArguments)
	}

	// 其余情况：直接使用中断前保存的参数执行原始工具
	return i.InvokableTool.InvokableRun(ctx, storedArguments, opts...)
}
