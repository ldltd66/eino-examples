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
// 本文件定义了顺序工作流（Sequential Workflow）所需的两个子代理：
// 1. PlannerAgent（规划代理）：根据主题生成详细的研究计划
// 2. WriterAgent（写作代理）：根据研究计划撰写完整的研究报告
//
// 执行流程：
// a. 规划代理接收研究主题，生成逻辑清晰的研究计划
// b. 规划代理通过 OutputKey("Plan") 将计划存入会话状态
// c. 写作代理读取计划（通过 {Plan} 占位符），扩展撰写完整报告
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建

package subagents

import (
	"context"
	"log"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// NewPlanAgent 创建并返回规划代理（PlannerAgent）。
//
// 功能说明：
// 该代理负责为给定的研究主题生成详细的研究计划：
// 1. 输出逻辑清晰、循序渐进的步骤化研究计划
// 2. 通过 OutputKey 配置将计划输出存储为名为 "Plan" 的状态值
// 3. 该状态值可供后续的写作代理读取和使用
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的规划代理
func NewPlanAgent() adk.Agent {
	// 创建规划代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "PlannerAgent",
		Description: "Generates a research plan based on a topic.",
		// 指令：作为专业研究规划专家，仅输出研究计划本身
		Instruction: `
You are an expert research planner. 
Your goal is to create a comprehensive, step-by-step research plan for a given topic. 
The plan should be logical, clear, and easy to follow.
The user will provide the research topic. Your output must ONLY be the research plan itself, without any conversational text, introductions, or summaries.`,
		Model: model.NewChatModel(),
		// 将代理输出存储为会话状态值 "Plan"
		// 后续的写作代理可以通过 {Plan} 占位符引用该输出
		OutputKey: "Plan",
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewWriterAgent 创建并返回写作代理（WriterAgent）。
//
// 功能说明：
// 该代理负责根据研究计划撰写完整的研究报告：
// 1. 读取规划代理生成的研究计划（通过 {Plan} 占位符注入）
// 2. 将计划扩展为结构化、深入、全面的学术报告
//
// 注意：
// 计划输出通过 OutputKey("Plan") 存储在状态值中，
// 写作代理可通过 {Plan} 模板占位符引用该计划内容。
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的写作代理
func NewWriterAgent() adk.Agent {
	// 创建写作代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "WriterAgent",
		Description: "Writes a report based on a research plan.",
		// 指令：作为专业学术写作者，根据 {Plan} 中的研究计划撰写完整报告
		Instruction: `
You are an expert academic writer.
You will be provided with a detailed research plan:
{Plan}

Your task is to expand on this plan to write a comprehensive, well-structured, and in-depth report.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}
