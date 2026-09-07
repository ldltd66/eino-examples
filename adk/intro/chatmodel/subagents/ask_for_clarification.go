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
// 本文件定义了一个"请求澄清"（ask_for_clarification）工具。
// 当用户请求信息不明确或缺少必要信息时，AI 代理可以使用该工具
// 向用户提出追问，获取缺失的信息后再继续任务。
//
// 核心机制：
// 1. 首次调用（无 NewInput）：通过返回 InterruptAndRerunErr 触发对话中断和重入，
//    让用户回答代理提出的问题
// 2. 恢复调用（有 NewInput）：返回用户提供的回答，继续执行任务
//
// 该工具通过 tool.Option 机制接收用户的新输入（NewInput）。
// 这在多轮对话中非常关键：代理提问 -> 用户回答 -> 代理恢复执行。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/compose: 组合构建工具（中断与重入错误）

package subagents

import (
	"context"
	"log"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
)

// askForClarificationOptions 定义该工具的自定义选项。
// 用于在恢复对话时传递用户的新输入（对澄清问题的回答）。
type askForClarificationOptions struct {
	NewInput *string // 用户对澄清问题的新输入，nil 表示第一次调用（无输入）
}

// WithNewInput 创建一个工具选项，用于设置用户的新输入。
// 该选项通常在 Runner 的 Resume 方法中通过 WithToolOptions 传递。
//
// 参数：
//   - input: 用户对澄清问题回答的文本内容
//
// 返回值：
//   - tool.Option: 封装了用户新输入的工具选项
func WithNewInput(input string) tool.Option {
	// 使用 WrapImplSpecificOptFn 将设置逻辑封装为工具选项
	return tool.WrapImplSpecificOptFn(func(t *askForClarificationOptions) {
		t.NewInput = &input // 将用户输入保存到选项中
	})
}

// AskForClarificationInput 定义澄清询问工具的输入参数结构。
// 包含代理需要向用户提出的具体问题。
type AskForClarificationInput struct {
	Question string `json:"question" jsonschema_description:"The specific question you want to ask the user to get the missing information"` // 要向用户提出的具体问题
}

// NewAskForClarificationTool 创建并返回一个"请求澄清"工具。
//
// 功能说明：
// 创建名为 "ask_for_clarification" 的可调用工具，允许 AI 代理
// 在用户请求信息不明确时向用户提出追问。
//
// 工作原理：
//   - 第一次调用：工具检查是否已有用户的新输入（NewInput）。
//     如果没有，返回 compose.NewInterruptAndRerunErr 错误，
//     该错误会中断当前对话流程，让用户回答问题，然后再次进入工具。
//   - 恢复调用：用户回答后，工具被携带 NewInput 选项重新调用，
//     此时返回用户的新输入作为工具输出，代理得以继续执行。
//
// 参数：
//   - 无
//
// 返回值：
//   - tool.InvokableTool: 可调用的请求澄清工具
func NewAskForClarificationTool() tool.InvokableTool {
	// 创建可携带工具选项的"可选项"工具
	t, err := utils.InferOptionableTool(
		"ask_for_clarification",
		"Call this tool when the user's request is ambiguous or lacks the necessary information to proceed. Use it to ask a follow-up question to get the details you need, such as the book's genre, before you can use other tools effectively.",
		// 工具的核心执行函数
		func(ctx context.Context, input *AskForClarificationInput, opts ...tool.Option) (output string, err error) {
			// 从工具选项中提取用户的新输入
			// nil 作为第一个参数表示使用默认选项集
			o := tool.GetImplSpecificOptions[askForClarificationOptions](nil, opts...)

			// 如果没有用户新输入，说明是第一次调用
			// 表示需要向用户提问，此时返回中断并重入错误
			if o.NewInput == nil {
				// InterruptAndRerunErr 会中断当前对话流程（暂停代理），
				// 让用户回答问题，然后从上次中断处继续执行
				return "", compose.NewInterruptAndRerunErr(input.Question)
			}

			// 用户回答后，返回用户的新输入
			output = *o.NewInput

			// 清空缓存的新输入，避免重复使用
			o.NewInput = nil
			return output, nil
		})
	if err != nil {
		log.Fatal(err)
	}
	return t
}
