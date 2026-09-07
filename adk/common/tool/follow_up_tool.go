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
// 本文件实现了一个"追问工具"（FollowUpTool），用于对话信息不完整时
// 向用户提出一系列问题以获取缺失的信息。
// 该工具是 Human-in-the-Loop（人机交互）模式的典型应用。
//
// 工作流程：
// 1. 代理需要更多信息时，调用 FollowUp 工具，传入要问的问题列表
// 2. 工具触发状态化中断（StatefulInterrupt），将问题呈现给用户
// 3. 用户在 UI 中回答问题
// 4. 对话恢复（Resume）后，工具返回用户的回答
//
// 关键机制：
// - FollowUpInfo: 用户交互时展示的信息（问题列表 + 用户回答填充）
// - FollowUpState: 中断期间保存的状态（问题列表）
// - StatefulInterrupt: 携带状态的中断机制
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口（中断机制）
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/schema: 模式（类型注册）

package tool

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
)

// FollowUpInfo 是中断期间向用户展示的信息。
// 包含要提出的问题列表，用户回答会填充到 UserAnswer 字段。
type FollowUpInfo struct {
	Questions  []string // 要向用户提出的问题列表
	UserAnswer string   // 用户回答（由用户填充）
}

// String 将追问信息格式化为向用户展示的文本。
// 将问题列表按编号逐行输出。
func (fi *FollowUpInfo) String() string {
	var sb strings.Builder
	sb.WriteString("We need more information. Please answer the following questions:\n")
	for i, q := range fi.Questions {
		_, _ = fmt.Fprintf(&sb, "%d. %s\n", i+1, q)
	}
	return sb.String()
}

// FollowUpState 是中断期间保存的追问状态。
// 保存问题列表，用于对话恢复后重建中断上下文。
type FollowUpState struct {
	Questions []string // 问题列表
}

// FollowUpToolInput 定义追问工具的输入参数结构（JSON Schema）。
// 用于指导模型构造正确的工具调用参数。
type FollowUpToolInput struct {
	Questions []string `json:"questions"` // 要向用户提出的问题列表
}

// init 在包初始化时注册追问相关类型。
// 注册后这些类型可以通过中断机制跨会话传递和序列化。
func init() {
	schema.Register[*FollowUpInfo]()
	schema.Register[*FollowUpState]()
}

// FollowUp 是追问工具的核心执行函数。
//
// 功能说明：
// 处理追问的两阶段流程：
// 1. 首次调用（未中断）：
//   - 创建 FollowUpInfo（向用户展示）和 FollowUpState（保存状态）
//   - 触发状态化中断，将问题呈现给用户
//
// 2. 恢复调用（已中断且目标是本工具）：
//   - 读取用户的回答（UserAnswer）
//   - 如果回答为空，返回错误
//   - 返回用户的回答作为工具输出
//
// 3. 恢复调用但目标是其他工具：
//   - 重新触发中断，恢复状态
//
// 参数：
//   - ctx: 上下文（包含中断和恢复状态）
//   - input: 工具输入，包含问题列表
//
// 返回值：
//   - string: 用户的回答
//   - error: 错误信息
func FollowUp(ctx context.Context, input *FollowUpToolInput) (string, error) {
	// 判断是否曾经中断过，并获取中断前保存的状态
	wasInterrupted, _, storedState := tool.GetInterruptState[*FollowUpState](ctx)

	if !wasInterrupted {
		// 首次调用：创建展示信息和状态信息
		info := &FollowUpInfo{Questions: input.Questions}
		state := &FollowUpState{Questions: input.Questions}

		// 触发状态化中断，将问题列表呈现给用户
		// 同时保存状态（问题列表），供恢复后使用
		return "", tool.StatefulInterrupt(ctx, info, state)
	}

	// 已中断：检查恢复目标是否是本工具
	isResumeTarget, hasData, resumeData := tool.GetResumeContext[*FollowUpInfo](ctx)

	if !isResumeTarget {
		// 恢复目标是其他工具：
		// 使用中断前保存的状态（问题列表）重新触发中断
		info := &FollowUpInfo{Questions: storedState.Questions}
		return "", tool.StatefulInterrupt(ctx, info, storedState)
	}

	// 恢复目标是本工具：检查用户是否提供了回答
	if !hasData || resumeData.UserAnswer == "" {
		return "", fmt.Errorf("tool resumed without a user answer")
	}

	// 返回用户的回答
	return resumeData.UserAnswer, nil
}

// GetFollowUpTool 创建并返回追问工具。
//
// 功能说明：
// 使用 utils.InferTool 基于函数签名推断创建工具，
// 生成工具的名称、描述和输入参数结构。
//
// 参数：
//   - 无
//
// 返回值：
//   - tool.InvokableTool: 可调用的追问工具
func GetFollowUpTool() tool.InvokableTool {
	// 通过函数签名推断创建工具
	t, err := utils.InferTool("FollowUpTool", "Asks the user for more information by providing a list of questions.", FollowUp)
	if err != nil {
		log.Fatal(err)
	}
	return t
}
