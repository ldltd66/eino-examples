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
// 本文件定义了用于实现"思考-反思"（Reflection）循环模式的两个子代理：
// 1. MainAgent（主代理）：负责解决用户的任务，生成解决方案
// 2. CritiqueAgent（批判代理）：负责审查主代理的工作成果，提供改进反馈，
//    当成果令人满意时，通过 exit_and_summarize 工具退出循环并输出最终总结
//
// 循环执行流程：
// a. 主代理生成解决方案
// b. 批判代理审查方案，发现问题则提出改进建议
// c. 主代理根据反馈重新生成方案
// d. 循环重复 b-c，直到批判代理认可方案质量
// e. 批判代理调用 exit_and_summarize 工具退出循环（通过 BreakLoopAction）
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建

package subagents

import (
	"context"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// NewMainAgent 创建并返回主代理（main_agent）。
//
// 功能说明：
// 主代理负责解决用户的任务，其角色定位：
// 1. 根据用户需求提供全面的解决方案
// 2. 专注于交付准确且完整的结果
// 3. 其输出将交由批判代理审查
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的主代理
func NewMainAgent() adk.Agent {
	// 创建主代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "main_agent",
		Description: "Main agent that attempts to solve the user's task.",
		// 指令：负责解决用户的任务，提供全面解决方案
		Instruction: `You are the main agent responsible for solving the user's task. 
Provide a comprehensive solution based on the given requirements. 
Focus on delivering accurate and complete results.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewCritiqueAgent 创建并返回批判代理（critique_agent）。
//
// 功能说明：
// 批判代理负责审查主代理的解决方案，其角色定位：
// 1. 分析主代理方案的准确性、完整性和质量
// 2. 发现问题时提供具体的改进反馈
// 3. 当方案令人满意时，调用 exit_and_summarize 工具退出循环
//
// 退出循环机制：
//   - 使用 SendToolGenAction 发送 NewBreakLoopAction("critique_agent")
//     触发循环代理的退出动作，防止无限循环
//   - ReturnDirectly 配置使 exit_and_summarize 工具调用后直接返回结果
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的批判代理
func NewCritiqueAgent() adk.Agent {
	// 创建退出并总结工具
	// 该工具用于在批判代理认可方案后退出循环并提供最终总结
	exitAndSummarizeTool, err := utils.InferTool("exit_and_summarize", "exit from the loop and provide a final summary response",
		func(ctx context.Context, req *exitAndSummarize) (string, error) {
			// 发送 BreakLoopAction 动作，向循环代理发出退出信号
			// 参数 "critique_agent" 指定退出动作的来源代理
			_ = adk.SendToolGenAction(ctx, "exit_and_summarize", adk.NewBreakLoopAction("critique_agent"))
			return req.Summary, nil
		})
	if err != nil {
		log.Fatalf("create tool failed, name=%v, err=%v", "exit_and_summarize", err)
	}

	// 创建批判代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "critique_agent",
		Description: "Critique agent that reviews the main agent's work and provides feedback.",
		// 指令：审查主代理的工作，发现问题时提供反馈，
		// 满意时调用 exit_and_summarize 工具退出循环
		Instruction: `You are a critique agent responsible for reviewing the main agent's work.
Analyze the provided solution for accuracy, completeness, and quality.
If you find issues or areas for improvement, provide specific feedback.
If the work is satisfactory, call the 'exit_and_summarize' tool and provide a final summary response.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 绑定退出并总结工具
				Tools: []tool.BaseTool{
					exitAndSummarizeTool,
				},
			},
			// 配置工具调用后直接返回结果
			// 当调用 exit_and_summarize 工具时，直接返回其输出而不再进入下一轮循环
			ReturnDirectly: map[string]bool{
				"exit_and_summarize": true,
			},
		},
	})
	if err != nil {
		log.Fatalf("create agent failed, name=%v, err=%v", "critique_agent", err)
	}
	return a
}

// exitAndSummarize 定义 exit_and_summarize 工具的输入参数结构。
// 包含批判代理对最终解决方案的总结内容。
type exitAndSummarize struct {
	Summary string `json:"summary" jsonschema_description:"final summary of the solution"` // 最终解决方案的总结
}
