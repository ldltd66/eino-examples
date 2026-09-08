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
// 本文件构建"深度代理（Deep Agent）"数据分析体系，演示在 deep 框架中加入
// 人工澄清提问（deep agent 在分析数据前先用 FollowUpTool 向用户澄清需求）：
// - rateLimitedModel / getRateLimitDelay / newRateLimitedModel：与前述示例相同，
//   包装模型以支持调用前限速（通过环境变量 RATE_LIMIT_DELAY_MS 控制）；
// - buildResearchAgent：研究子代理，用 search 工具检索市场数据；
// - buildAnalysisAgent：分析子代理，用 analyze 工具生成洞察；
// - NewDataAnalysisDeepAgent：组装 deep 代理：主代理先调用 FollowUpTool
//   向用户澄清（触发人机中断，见 main.go），再调度研究/分析子代理完成分析；
//   工具节点挂载 errorremover 中间件以过滤失败的工具调用结果。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（ChatModelAgent、ToolsConfig）
// - github.com/cloudwego/eino/adk/prebuilt/deep: 深度代理框架
// - github.com/cloudwego/eino/components/model: 模型接口
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 消息与工具信息类型
// - github.com/cloudwego/eino-examples/adk/common/{model,tool}: 通用模型、FollowUp 工具
// - github.com/cloudwego/eino-examples/components/tool/middlewares/errorremover: 失败工具结果移除中间件
package main

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/deep"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	commonModel "github.com/cloudwego/eino-examples/adk/common/model"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
	"github.com/cloudwego/eino-examples/components/tool/middlewares/errorremover"
)

// rateLimitedModel 包装一个 ToolCallingChatModel，在每次 Generate/Stream 之前
// 固定 sleep delay 时长，模拟模型调用限速（便于观察多轮/并发调用）。
type rateLimitedModel struct {
	m     model.ToolCallingChatModel // 被包装的原始模型
	delay time.Duration              // 每次调用前需要等待的时长
}

// WithTools 透传工具绑定，并保持限速包装。
func (r *rateLimitedModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	newM, err := r.m.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &rateLimitedModel{newM, r.delay}, nil
}

// Generate 在延迟指定时长后生成一次对话回复。
func (r *rateLimitedModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	time.Sleep(r.delay)
	return r.m.Generate(ctx, input, opts...)
}

// Stream 在延迟指定时长后流式生成对话回复。
func (r *rateLimitedModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	time.Sleep(r.delay)
	return r.m.Stream(ctx, input, opts...)
}

// getRateLimitDelay 从环境变量 RATE_LIMIT_DELAY_MS 读取限速延迟（毫秒）。
// 读取失败或未设置时返回 0（不限速）。
func getRateLimitDelay() time.Duration {
	delayMs := os.Getenv("RATE_LIMIT_DELAY_MS")
	if delayMs == "" {
		return 0
	}
	ms, err := strconv.Atoi(delayMs)
	if err != nil {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// newRateLimitedModel 创建一个模型，若设置了限速延迟则返回限速包装模型，否则用普通模型。
func newRateLimitedModel() model.ToolCallingChatModel {
	delay := getRateLimitDelay()
	if delay == 0 {
		return commonModel.NewChatModel()
	}
	return &rateLimitedModel{
		m:     commonModel.NewChatModel(),
		delay: delay,
	}
}

// buildResearchAgent 构建"研究子代理"：使用 search 工具检索信息，收集数据。
//
// 参数：
//   - ctx: 上下文
//   - m: 底层对话模型
//
// 返回值：
//   - adk.Agent: 研究子代理
//   - error: 创建失败的错误
func buildResearchAgent(ctx context.Context, m model.ToolCallingChatModel) (adk.Agent, error) {
	searchTool, err := NewSearchTool(ctx)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "ResearchAgent",
		Description: "A research agent that can search for information and gather data on various topics.",
		Instruction: `You are a research agent specialized in gathering information.
Use the search tool to find relevant information for the given task.
Provide comprehensive and accurate results.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{searchTool}, // 检索工具
			},
		},
		MaxIterations: 10,
	})
}

// buildAnalysisAgent 构建"分析子代理"：使用 analyze 工具处理数据并生成洞察。
//
// 参数：
//   - ctx: 上下文
//   - m: 底层对话模型
//
// 返回值：
//   - adk.Agent: 分析子代理
//   - error: 创建失败的错误
func buildAnalysisAgent(ctx context.Context, m model.ToolCallingChatModel) (adk.Agent, error) {
	analyzeTool, err := NewAnalyzeTool(ctx)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "AnalysisAgent",
		Description: "An analysis agent that processes data and generates insights.",
		Instruction: `You are an analysis agent specialized in processing data and generating insights.
Use the analyze tool to process data and provide meaningful analysis.
Present your findings clearly and concisely.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{analyzeTool}, // 分析工具
			},
		},
		MaxIterations: 10,
	})
}

// NewDataAnalysisDeepAgent 构建"数据分析深度代理"：
// - 主代理指令要求在任何分析之前必须先用 FollowUpTool 向用户澄清
//   （兴趣行业、时间范围、分析类型、风险偏好四类问题），得到回答后才
//   调度 ResearchAgent / AnalysisAgent 子代理进行分析；
// - FollowUpTool 在工具节点上挂载 errorremover 中间件，过滤失败的调用结果；
// - 子代理通过 deep 框架进行递归调用，最多迭代 50 次。
//
// 参数：
//   - ctx: 上下文
//   - m: 底层对话模型
//
// 返回值：
//   - adk.Agent: 深度分析代理
//   - error: 创建失败的错误
func NewDataAnalysisDeepAgent(ctx context.Context, m model.ToolCallingChatModel) (adk.Agent, error) {
	// 研究子代理
	researchAgent, err := buildResearchAgent(ctx, m)
	if err != nil {
		return nil, err
	}

	// 分析子代理
	analysisAgent, err := buildAnalysisAgent(ctx, m)
	if err != nil {
		return nil, err
	}

	// 澄清提问工具（触发人工中断）
	followUpTool := tool2.GetFollowUpTool()

	return deep.New(ctx, &deep.Config{
		Name:        "DataAnalysisAgent",
		Description: "A deep agent for comprehensive data analysis tasks that may require clarification from users.",
		Instruction: `You are a data analysis agent that helps users analyze market data and provide insights.

IMPORTANT: Before starting any analysis, you MUST first use the FollowUpTool to ask the user clarifying questions to understand:
1. What specific market sectors or industries they are interested in (e.g., technology, finance, healthcare)
2. What time period they want to analyze (e.g., last quarter, year-to-date, specific dates)
3. What type of analysis they need (e.g., trend analysis, comparison, statistical analysis)
4. Their risk tolerance for investment recommendations (e.g., conservative, moderate, aggressive)

Only after receiving answers from the user should you proceed with the analysis using the ResearchAgent and AnalysisAgent.

Available tools:
- FollowUpTool: Use this FIRST to ask clarifying questions before any analysis
- ResearchAgent: Use to search for market data and information
- AnalysisAgent: Use to analyze data and generate insights`,
		ChatModel: m,
		SubAgents: []adk.Agent{researchAgent, analysisAgent}, // 研究 + 分析两个子代理
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools:               []tool.BaseTool{followUpTool},
				ToolCallMiddlewares: []compose.ToolMiddleware{errorremover.Middleware()}, // 挂载失败结果移除中间件
			},
		},
		MaxIteration: 50, // 最多 50 次迭代
	})
}
