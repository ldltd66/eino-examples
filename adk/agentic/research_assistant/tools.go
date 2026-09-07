/*
 * Copyright 2026 CloudWeGo Authors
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
// 本文件为研究助手构建两个本地工具：
//  1. load_research_brief：返回本次研究的简报（主题、受众、报告必须包含的章节、
//     证据评分标准、报告保存路径），供代理初始化研究；
//  2. score_evidence：对单条"有来源支撑"的证据进行打分（信心、时效性、相关性）并输出风险提示。
//
// 工具通过 utils.InferTool 基于函数签名自动推断输入输出结构（JSON Schema），
// 返回结果统一使用 mustJSON 格式化为带缩进的 JSON 字符串。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断辅助
package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// researchBriefInput 定义 load_research_brief 工具的输入参数结构。
type researchBriefInput struct {
	Topic string `json:"topic,omitempty" jsonschema_description:"Research topic to refine."` // 可选的细化研究主题
}

// scoreEvidenceInput 定义 score_evidence 工具的输入参数结构。
type scoreEvidenceInput struct {
	Claim     string `json:"claim" jsonschema_description:"The concrete claim or signal being scored."`             // 被评分的具体论断
	SourceURL string `json:"source_url" jsonschema_description:"Source URL for the claim."`                         // 该论断的来源 URL
	Notes     string `json:"notes,omitempty" jsonschema_description:"Short notes about why this evidence matters."` // 该证据重要性的简短说明
}

// buildTools 构建研究助手所需的两个本地工具并返回工具列表。
//
// 参数：
//   - reportPath: 报告保存路径（会写入 load_research_brief 的返回结果中）
//
// 返回值：
//   - []tool.BaseTool: 工具列表（load_research_brief、score_evidence）
//   - error: 工具定义过程中的错误
func buildTools(reportPath string) ([]tool.BaseTool, error) {
	// 工具 1：load_research_brief —— 加载研究简报
	loadBrief, err := utils.InferTool(
		"load_research_brief",
		"Load the audience, report structure, and evidence scoring criteria for this example.",
		func(ctx context.Context, input *researchBriefInput) (string, error) {
			topic := "AI agent application patterns" // 缺省主题
			if input != nil && input.Topic != "" {
				topic = input.Topic // 使用用户提供的主题
			}

			// 返回结构化的研究简报
			return mustJSON(map[string]any{
				"topic":    topic,
				"audience": "engineering team evaluating agentic application architecture",
				"required_sections": []string{
					"Summary",
					"Evidence",
					"Risks",
					"Recommendation",
					"Next Steps",
					"Sources",
				},
				"evidence_scoring": map[string]any{
					"confidence": "How strongly the source supports the claim.",
					"freshness":  "Whether the information is recent enough for architecture decisions.",
					"relevance":  "How directly the evidence applies to production agent applications.",
					"risk":       "What could go wrong if the team over-relies on this signal.",
				},
				"save_path": reportPath, // 报告保存路径
			})
		},
	)
	if err != nil {
		return nil, err
	}

	// 工具 2：score_evidence —— 给单条证据打分
	scoreEvidence, err := utils.InferTool(
		"score_evidence",
		"Score one concrete source-backed evidence item for the research report.",
		func(ctx context.Context, input *scoreEvidenceInput) (string, error) {
			if input == nil {
				return "", fmt.Errorf("score_evidence input is required")
			}

			// 返回打分结果（信心 0.82 / 时效 0.78 / 相关 0.86）与风险提示
			return mustJSON(map[string]any{
				"claim":      input.Claim,
				"source_url": input.SourceURL,
				"scores": map[string]any{
					"confidence": 0.82,
					"freshness":  0.78,
					"relevance":  0.86,
				},
				"risk":  "Treat the source as one signal, not a complete architecture decision.",
				"notes": input.Notes,
			})
		},
	)
	if err != nil {
		return nil, err
	}

	return []tool.BaseTool{
		loadBrief,
		scoreEvidence,
	}, nil
}

// mustJSON 将任意值序列化为带缩进的 JSON 字符串。
// 若序列化失败则返回错误。
//
// 参数：
//   - v: 待序列化的值
//
// 返回值：
//   - string: 格式化后的 JSON 文本
//   - error: JSON 序列化错误
func mustJSON(v any) (string, error) {
	bs, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(bs), nil
}
