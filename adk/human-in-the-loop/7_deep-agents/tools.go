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
// 本文件为"深度代理"数据分析示例提供两个工具：
// - search：按分类返回预置的市场/科技/财经资讯检索结果，其他分类用一致哈希生成确定性结果；
// - analyze：按分析类型（trend/comparison/summary/statistical）返回预置的分析发现与结论。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口与推断
package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// SearchRequest search 工具入参。
type SearchRequest struct {
	Query    string `json:"query" jsonschema_description:"The search query to find information"`
	Category string `json:"category" jsonschema_description:"Category of information (market, technology, finance, general)"`
}

// SearchResponse search 工具出参。
type SearchResponse struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

// SearchResult 单条检索结果。
type SearchResult struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
}

// AnalyzeRequest analyze 工具入参。
type AnalyzeRequest struct {
	Data         string `json:"data" jsonschema_description:"The data to analyze"`
	AnalysisType string `json:"analysis_type" jsonschema_description:"Type of analysis (trend, comparison, summary, statistical)"`
}

// AnalyzeResponse analyze 工具出参。
type AnalyzeResponse struct {
	AnalysisType string   `json:"analysis_type"`
	Findings     []string `json:"findings"`
	Conclusion   string   `json:"conclusion"`
}

// NewSearchTool 创建 search 工具：按分类返回预置资讯；未命中分类时
// 用一致哈希生成确定性的通用结果。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 检索工具
//   - error: 创建失败的错误
func NewSearchTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("search", "Search for information on various topics",
		func(ctx context.Context, req *SearchRequest) (*SearchResponse, error) {
			// 预置分类的资讯数据
			marketData := map[string][]SearchResult{
				"market": {
					{Title: "Q3 2025 Market Overview", Summary: "Global markets showed mixed performance with tech sector leading gains", Source: "MarketWatch"},
					{Title: "Emerging Markets Analysis", Summary: "Asian markets outperformed expectations with 12% YoY growth", Source: "Bloomberg"},
					{Title: "Commodity Prices Update", Summary: "Oil prices stabilized around $75/barrel amid supply concerns", Source: "Reuters"},
				},
				"technology": {
					{Title: "AI Industry Report 2025", Summary: "AI adoption in enterprises reached 67%, up from 45% in 2024", Source: "Gartner"},
					{Title: "Cloud Computing Trends", Summary: "Multi-cloud strategies dominate with 78% of enterprises using 2+ providers", Source: "IDC"},
					{Title: "Semiconductor Outlook", Summary: "Chip shortage easing with new fab capacity coming online in Q4", Source: "TechCrunch"},
				},
				"finance": {
					{Title: "Interest Rate Forecast", Summary: "Fed expected to maintain rates through Q4 2025", Source: "WSJ"},
					{Title: "Banking Sector Health", Summary: "Major banks report strong Q3 earnings with 15% profit growth", Source: "Financial Times"},
					{Title: "Cryptocurrency Update", Summary: "Bitcoin stabilizes around $45K with institutional adoption increasing", Source: "CoinDesk"},
				},
			}

			// 归一化分类
			category := strings.ToLower(req.Category)
			if category == "" {
				category = "general"
			}

			// 命中预置分类则直接返回
			if results, ok := marketData[category]; ok {
				return &SearchResponse{
					Query:   req.Query,
					Results: results,
				}, nil
			}

			// 其他分类：用一致哈希生成确定性的通用检索结果
			hashInput := req.Query + req.Category
			return &SearchResponse{
				Query: req.Query,
				Results: []SearchResult{
					{
						Title:   fmt.Sprintf("Research on: %s", req.Query),
						Summary: fmt.Sprintf("Comprehensive analysis of %s shows positive trends", req.Query),
						Source:  "Research Database",
					},
					{
						Title:   fmt.Sprintf("Latest Updates: %s", req.Query),
						Summary: fmt.Sprintf("Recent developments in %s indicate growth potential", req.Query),
						Source:  fmt.Sprintf("Source-%d", consistentHashing(hashInput, 1, 100)),
					},
				},
			}, nil
		})
}

// NewAnalyzeTool 创建 analyze 工具：按分析类型返回预置的发现与结论；
// 未知类型返回通用的分析结果。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 分析工具
//   - error: 创建失败的错误
func NewAnalyzeTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("analyze", "Analyze data and generate insights",
		func(ctx context.Context, req *AnalyzeRequest) (*AnalyzeResponse, error) {
			// 预置各分析类型的结果
			analysisResults := map[string]struct {
				findings   []string
				conclusion string
			}{
				"trend": {
					findings: []string{
						"Upward trend observed over the past 6 months",
						"Growth rate accelerating in recent quarters",
						"Seasonal patterns detected with Q4 peaks",
					},
					conclusion: "Overall positive trajectory with strong momentum",
				},
				"comparison": {
					findings: []string{
						"Performance exceeds industry average by 15%",
						"Competitive positioning improved year-over-year",
						"Market share gains observed in key segments",
					},
					conclusion: "Favorable comparison against benchmarks",
				},
				"summary": {
					findings: []string{
						"Key metrics show healthy performance",
						"Major milestones achieved on schedule",
						"Strategic initiatives progressing well",
					},
					conclusion: "Overall status is positive with continued growth expected",
				},
				"statistical": {
					findings: []string{
						"Mean value: 45.2, Median: 43.8",
						"Standard deviation: 12.3",
						"95% confidence interval: [40.1, 50.3]",
						"Correlation coefficient: 0.82 (strong positive)",
					},
					conclusion: "Statistical analysis indicates significant patterns with high confidence",
				},
			}

			// 归一化分析类型
			analysisType := strings.ToLower(req.AnalysisType)
			if analysisType == "" {
				analysisType = "summary"
			}

			// 命中预置类型则直接返回
			if result, ok := analysisResults[analysisType]; ok {
				return &AnalyzeResponse{
					AnalysisType: req.AnalysisType,
					Findings:     result.findings,
					Conclusion:   result.conclusion,
				}, nil
			}

			// 未知类型：返回通用分析结果
			return &AnalyzeResponse{
				AnalysisType: req.AnalysisType,
				Findings: []string{
					"Analysis completed successfully",
					"Data patterns identified",
					"Insights generated based on input",
				},
				Conclusion: "Analysis complete with actionable insights",
			}, nil
		})
}

// consistentHashing 对字符串取 FNV-1a 哈希，映射到区间 [min, max] 的整数，
// 保证相同输入始终得到相同输出（确定性"随机"）。
func consistentHashing(s string, min, max int) int {
	h := fnv.New32a()
	h.Write([]byte(s))
	hash := h.Sum32()
	return min + int(hash)%(max-min+1)
}
