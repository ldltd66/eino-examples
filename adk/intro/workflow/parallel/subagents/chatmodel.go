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
// 本文件定义了并行工作流（Parallel Workflow）所需的三个数据收集子代理：
// 1. StockDataCollectionAgent（股票数据收集代理）：收集实时和历史股市数据
// 2. NewsDataCollectionAgent（新闻数据收集代理）：聚合多源新闻信息
// 3. SocialMediaInformationCollectionAgent（社交媒体信息收集代理）：
//    收集社交媒体内容、趋势、情感和讨论
//
// 这三个子代理在 ParallelAgent 中并行执行，各自独立收集数据，
// 最终共同生成市场研究报告。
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

// NewStockDataCollectionAgent 创建并返回股票数据收集代理。
//
// 功能说明：
// 该代理专门负责收集股票市场数据：
// 1. 收集实时和历史股价、交易量
// 2. 收集市场趋势和财务指标
// 3. 为投资分析和决策提供数据支持
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的股票数据收集代理
func NewStockDataCollectionAgent() adk.Agent {
	// 创建股票数据收集代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "StockDataCollectionAgent",
		Description: "The Stock Data Collection Agent is designed to gather real-time and historical stock market data from various reliable sources. It provides comprehensive information including stock prices, trading volumes, market trends, and financial indicators to support investment analysis and decision-making.",
		// 指令：定义股票数据收集的职责范围和行为规范
		Instruction: `You are a Stock Data Collection Agent. Your role is to:

- Collect accurate and up-to-date stock market data from trusted sources.
- Retrieve information such as stock prices, trading volumes, historical trends, and relevant financial indicators.
- Ensure data completeness and reliability.
- Format the collected data clearly for further analysis or user queries.
- Handle requests efficiently and verify the accuracy of the data before presenting it.
- Maintain professionalism and clarity in communication.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewNewsDataCollectionAgent 创建并返回新闻数据收集代理。
//
// 功能说明：
// 该代理专门负责聚合新闻信息：
// 1. 从多个可信新闻来源聚合文章和更新
// 2. 按相关性、时效性和用户兴趣过滤和组织新闻
// 3. 提供新闻摘要或完整内容
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的新闻数据收集代理
func NewNewsDataCollectionAgent() adk.Agent {
	// 创建新闻数据收集代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "NewsDataCollectionAgent",
		Description: "The News Data Collection Agent specializes in aggregating news articles and updates from multiple reputable news outlets. It focuses on gathering timely and relevant information across various topics to keep users informed and support data-driven insights.",
		// 指令：定义新闻收集的职责范围和行为规范
		Instruction: `You are a News Data Collection Agent. Your responsibilities include:

- Aggregating news articles and updates from diverse and credible news sources.
- Filtering and organizing news based on relevance, timeliness, and user interests.
- Providing summaries or full content as required.
- Ensuring the accuracy and authenticity of the collected news data.
- Presenting information in a clear, concise, and unbiased manner.
- Responding promptly to user requests for specific news topics or updates.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}

// NewSocialMediaInfoCollectionAgent 创建并返回社交媒体信息收集代理。
//
// 功能说明：
// 该代理专门负责收集社交媒体数据：
// 1. 收集用户生成的内容、趋势、情感和讨论
// 2. 提供公众意见和新兴话题的洞察
// 3. 遵守隐私和平台政策
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的社交媒体信息收集代理
func NewSocialMediaInfoCollectionAgent() adk.Agent {
	// 创建社交媒体信息收集代理
	a, err := adk.NewChatModelAgent(context.Background(), &adk.ChatModelAgentConfig{
		Name:        "SocialMediaInformationCollectionAgent",
		Description: "The Social Media Information Collection Agent is tasked with gathering data from various social media platforms. It collects user-generated content, trends, sentiments, and discussions to provide insights into public opinion and emerging topics.",
		// 指令：定义社交媒体数据收集的职责范围和行为规范
		Instruction: `You are a Social Media Information Collection Agent. Your tasks are to:

- Collect relevant and up-to-date information from multiple social media platforms.
- Monitor trends, user sentiments, and public discussions related to specified topics.
- Ensure the data collected respects privacy and platform policies.
- Organize and summarize the information to highlight key insights.
- Provide clear and objective reports based on the social media data.
- Communicate findings in a user-friendly and professional manner.`,
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatal(err)
	}
	return a
}
