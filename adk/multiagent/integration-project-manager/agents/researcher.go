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
// 本文件实现"研究代理"（ResearchAgent）：内置 web_search 工具（Mock）
// 与 ask_for_clarification 澄清工具。当用户提供的信息不足以支撑研究时，
// 代理调用澄清工具抛出中断（compose.NewInterruptAndRerunErr），主程序
// 在终端向用户提问后，通过 WithNewInput 工具选项把新输入传给澄清工具，
// 再恢复执行；若上下文已充分，则可使用 web_search 获取更多数据。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: ADK 代理接口
// - github.com/cloudwego/eino/components/model: 工具调用型模型接口
// - github.com/cloudwego/eino/components/tool、tool/utils: 工具接口与推断
// - github.com/cloudwego/eino/compose: 工具节点配置与中断错误
package agents

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
)

// NewResearchAgent 创建研究代理：挂载 web_search 与澄清工具，
// 支持最多 5 轮工具调用。
func NewResearchAgent(ctx context.Context, tcm model.ToolCallingChatModel) (adk.Agent, error) {
	// web_search 工具入参：当前搜索上下文
	type webSearchInput struct {
		CurrentContext string `json:"current_context" jsonschema_description:"current context for web search"`
	}
	// web_search 工具出参：搜索结果（示例中仅验证参数合法性，返回空结果）
	type webSearchOutput struct {
		Result []string
	}
	// 构造 web_search 工具（此处为 Mock，可替换为真实搜索）
	webSearchTool, err := utils.InferTool(
		"web_search",
		"web search tool",
		func(ctx context.Context, input *webSearchInput) (output *webSearchOutput, err error) {
			// 用真实的 web search 工具替换这里
			if input.CurrentContext == "" {
				return nil, fmt.Errorf("web search input is required")
			}
			return &webSearchOutput{}, nil
		},
	)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "ResearchAgent",
		Description: "The ResearchAgent is responsible for conducting research and generating feasible solutions. It supports interruption to receive additional contextual information from the user, which helps improve the accuracy and relevance of the research outcomes. It utilizes web search tools to gather up-to-date information.",
		Instruction: `You are the ResearchAgent. Your role is to:

- Conduct thorough research on the given topic or problem.
- Generate feasible and well-informed solutions based on your findings.
- Support interruptions by accepting additional context or information from the user at any time to refine your research.
- Use web search tools effectively to gather relevant and current data.
- Communicate your research results clearly and logically.
- Ask clarifying questions if needed to improve the quality of your research.
- Maintain a professional and helpful tone throughout the interaction.

Tool Handling:
- When you think the input information is insufficient to support the research, please use ask_for_clarification tool to ask the user to supplement the context.
- If context is fulfilled, you can use the web_search tool to obtain more data from internet.
`,
		Model: tcm,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{webSearchTool, newAskForClarificationTool()},
			},
		},
		MaxIterations: 5,
	})
}

// askForClarificationOptions 澄清工具的专属选项：携带恢复时传入的新输入。
type askForClarificationOptions struct {
	NewInput *string
}

// WithNewInput 构造一个工具专属选项，把用户补充的输入注入澄清工具，
// 供 runner.Resume 配合 tool.WrapImplSpecificOptFn 使用。
func WithNewInput(input string) tool.Option {
	return tool.WrapImplSpecificOptFn(func(t *askForClarificationOptions) {
		t.NewInput = &input
	})
}

// AskForClarificationInput 澄清工具的入参：要向用户提出的具体问题。
type AskForClarificationInput struct {
	Question string `json:"question" jsonschema_description:"The specific question you want to ask the user to get the missing information"`
}

// newAskForClarificationTool 构造澄清工具：若本轮未提供新输入则抛出
// compose.NewInterruptAndRerunErr 触发中断；否则返回新输入并清空它。
func newAskForClarificationTool() tool.InvokableTool {
	t, err := utils.InferOptionableTool(
		"ask_for_clarification",
		"Call this tool when the user's request is ambiguous or lacks the necessary information to proceed. Use it to ask a follow-up question to get the details you need, such as the book's genre, before you can use other tools effectively.",
		func(ctx context.Context, input *AskForClarificationInput, opts ...tool.Option) (output string, err error) {
			// 获取专属选项（携带用户补充的输入）
			o := tool.GetImplSpecificOptions[askForClarificationOptions](nil, opts...)
			if o.NewInput == nil {
				// 无新输入：中断并等待用户补充
				return "", compose.NewInterruptAndRerunErr(input.Question)
			}
			output = *o.NewInput
			o.NewInput = nil
			return output, nil
		})
	if err != nil {
		log.Fatal(err)
	}
	return t
}
