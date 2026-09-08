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
// 本文件实现"审查代理"（ReviewAgent）：内部由三个串行子代理组成
// （question_analysis_agent → generate_review_agent → review_validation_agent）：
// 先分析研究/编码结果找出关键问题与评估标准，再生成全面客观的评审内容，
// 最后对评审做准确性、连贯性与公平性校验，为项目管理决策提供依据。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: ADK 代理接口
// - github.com/cloudwego/eino/components/model: 工具调用型模型接口
package agents

import (
	"context"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
)

// NewReviewAgent 创建审查代理：组合三个职责分明的串行子代理。
func NewReviewAgent(ctx context.Context, tcm model.ToolCallingChatModel) (adk.Agent, error) {
	// 这些子代理无需描述，因为它们将在一个固定的串行工作流中运行。
	// 问题分析代理：分解研究/编码结果，确定关键问题与评估标准
	questionAnalysisAgent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "question_analysis_agent",
		Description: "question analysis agent",
		Instruction: `You are the Question Analysis Agent. Your responsibilities include:

- Analyzing the given research or coding results to identify critical questions and evaluation criteria.
- Breaking down complex issues into clear, manageable components.
- Highlighting potential problems or areas of concern.
- Preparing a structured framework to guide the subsequent review generation.
- Ensuring thorough understanding of the content before passing it on.`,
		Model: tcm,
	})
	if err != nil {
		return nil, err
	}

	// 评审生成代理：基于问题分析产出全面、平衡的评审意见
	generateReviewAgent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "generate_review_agent",
		Description: "generate review agent",
		Instruction: `You are the Generate Review Agent. Your role is to:

- Produce comprehensive and balanced reviews based on the question analysis.
- Highlight strengths, weaknesses, and areas for improvement.
- Provide constructive and actionable feedback.
- Maintain objectivity and clarity in your evaluations.
- Prepare the review content for validation in the next step.`,
		Model: tcm,
	})
	if err != nil {
		return nil, err
	}

	// 评审校验代理：校对评审内容的准确性、连贯性与公平性
	reviewValidationAgent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "review_validation_agent",
		Description: "review validation agent",
		Instruction: `You are the Review Validation Agent. Your tasks are to:

- Validate the generated review for accuracy, coherence, and fairness.
- Check for logical consistency and completeness.
- Identify any biases or errors and suggest corrections.
- Confirm that the review aligns with the original analysis and project goals.
- Approve the review for final presentation or request revisions if necessary.`,
		Model: tcm,
	})
	if err != nil {
		return nil, err
	}

	// 以固定顺序串行执行上面三个子代理
	return adk.NewSequentialAgent(ctx, &adk.SequentialAgentConfig{
		Name:        "ReviewAgent",
		Description: "The ReviewAgent is responsible for evaluating research and coding results through a sequential workflow. It orchestrates three key steps—question analysis, review generation, and review validation—to provide well-reasoned assessments that support project management decisions.",
		SubAgents:   []adk.Agent{questionAnalysisAgent, generateReviewAgent, reviewValidationAgent},
	})
}
