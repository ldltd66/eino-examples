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
// 本示例演示了如何使用 StreamableGraphTool 将 eino 组合图（Graph）
// 封装为一个支持流式输出的研究工具（research_topic）。
// 该工具并行搜索多个数据源（网页、知识库、本地文件），
// 然后综合结果生成研究报告，并以流式方式输出。
//
// 图（Graph）的处理流程：
// a. 并行搜索节点（parallel_search）：并行执行三个模拟搜索
//    （网页搜索、知识库搜索、本地文件搜索）
// b. 提示词输入准备节点（prepare_prompt_input）：组装综合报告的提示词输入
// c. 提示词模板节点（prepare_prompt）：应用综合报告提示词
// d. 模型综合节点（synthesize）：模型综合多源信息生成报告并流式输出
//
// 主要功能：
// 1. 创建多源研究工具（research_topic）
// 2. 通过 ReturnDirectly 配置让工具结果直接返回给用户
// 3. 演示图的并行执行和流式输出
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/prompt: 提示词模板
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具（Graph）
// - github.com/cloudwego/eino/schema: 消息定义
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/tool/graphtool: 图工具封装

package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/tool/graphtool"
)

// ResearchInput 定义研究工具的输入参数结构。
// 包含要研究的话题或问题。
type ResearchInput struct {
	Query string `json:"query" jsonschema_description:"The research topic or question to investigate"` // 研究话题或问题
}

// mockWebSearch 模拟网页搜索。
// 通过休眠 100ms 模拟网络延迟，返回格式化的网页搜索结果。
func mockWebSearch(ctx context.Context, query string) (string, error) {
	time.Sleep(100 * time.Millisecond) // 模拟搜索延迟
	return fmt.Sprintf(`Web Search Results for "%s":
1. Wikipedia: %s is a widely discussed topic with multiple perspectives...
2. News Article: Recent developments in %s show promising trends...
3. Research Paper: A comprehensive study on %s reveals key insights...`, query, query, query, query), nil
}

// mockKnowledgeBaseSearch 模拟知识库搜索。
// 通过休眠 80ms 模拟延迟，返回格式化的内部知识库搜索结果。
func mockKnowledgeBaseSearch(ctx context.Context, query string) (string, error) {
	time.Sleep(80 * time.Millisecond) // 模拟搜索延迟
	return fmt.Sprintf(`Knowledge Base Results for "%s":
- Internal Doc #1: Company guidelines related to %s...
- Internal Doc #2: Best practices for handling %s...
- FAQ Entry: Common questions about %s answered...`, query, query, query, query), nil
}

// mockLocalFileSearch 模拟本地文件搜索。
// 通过休眠 50ms 模拟延迟，返回格式化的本地文件搜索结果。
func mockLocalFileSearch(ctx context.Context, query string) (string, error) {
	time.Sleep(50 * time.Millisecond) // 模拟搜索延迟
	return fmt.Sprintf(`Local File Results for "%s":
- notes/research_%s.md: Personal notes on %s...
- docs/guide_%s.txt: Step-by-step guide for %s...`, query, strings.ReplaceAll(query, " ", "_"), query, strings.ReplaceAll(query, " ", "_"), query), nil
}

// searchResults 汇总三个数据源的搜索结果。
// 作为并行搜索节点的输出类型。
type searchResults struct {
	Query        string // 原始研究查询
	WebResults   string // 网页搜索结果
	KBResults    string // 知识库搜索结果
	LocalResults string // 本地文件搜索结果
}

// NewResearchTool 创建并返回多源研究工具（research_topic）。
//
// 功能说明：
// 使用 compose.Graph 构建一个多源研究的并行流程图：
// 1. 并行搜索节点：同时启动三个搜索 goroutine（网页、知识库、本地文件）
// 2. 提示词输入准备节点：将搜索结果组装为综合提示词的输入
// 3. 提示词模板节点：应用研究分析师提示词
// 4. 模型综合节点：模型综合多源信息生成研究报告（流式输出）
//
// 图结构：
// START -> parallel_search -> prepare_prompt_input -> prepare_prompt
//
//	-> synthesize -> END
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.StreamableTool: 支持流式调用的研究工具
//   - error: 创建过程中的错误
func NewResearchTool(ctx context.Context) (tool.StreamableTool, error) {
	// 创建聊天模型
	cm := model.NewChatModel()

	// 综合报告提示词模板
	// 指导模型扮演研究分析师，综合多个来源的信息生成摘要
	synthesizePrompt := prompt.FromMessages(schema.FString,
		schema.SystemMessage(`You are a research analyst. Synthesize the following search results from multiple sources into a coherent summary.
Focus on the most relevant and reliable information. Identify any conflicting information across sources.
Be concise but comprehensive. Output the summary directly without any JSON formatting.`),
		schema.UserMessage(`Research Query: {query}

Web Search Results:
{web_results}

Knowledge Base Results:
{kb_results}

Local File Results:
{local_results}

Please synthesize these results into a comprehensive summary:`))

	// 创建研究流程图（Graph）
	// 输入类型为 *ResearchInput，输出类型为 *schema.Message
	graph := compose.NewGraph[*ResearchInput, *schema.Message]()

	// 节点 1：并行搜索节点
	// 同时启动三个搜索 goroutine，收集结果后汇总
	_ = graph.AddLambdaNode("parallel_search", compose.InvokableLambda(func(ctx context.Context, input *ResearchInput) (*searchResults, error) {
		fmt.Println("  [Graph] Starting parallel searches...")

		// 定义内部结果结构，用于通过 channel 收集搜索结果
		type result struct {
			source string // 数据源标识
			data   string // 搜索结果数据
			err    error  // 错误信息
		}

		// 创建缓冲为 3 的结果通道（对应三个搜索源）
		resultCh := make(chan result, 3)

		// 并行启动网页搜索
		go func() {
			data, err := mockWebSearch(ctx, input.Query)
			resultCh <- result{source: "web", data: data, err: err}
		}()

		// 并行启动知识库搜索
		go func() {
			data, err := mockKnowledgeBaseSearch(ctx, input.Query)
			resultCh <- result{source: "kb", data: data, err: err}
		}()

		// 并行启动本地文件搜索
		go func() {
			data, err := mockLocalFileSearch(ctx, input.Query)
			resultCh <- result{source: "local", data: data, err: err}
		}()

		// 初始化汇总结果结构
		results := &searchResults{Query: input.Query}

		// 从通道中收集 3 个搜索结果
		for i := 0; i < 3; i++ {
			r := <-resultCh
			if r.err != nil {
				return nil, r.err // 任一搜索失败则整体失败
			}
			// 根据来源将结果分配到对应字段
			switch r.source {
			case "web":
				results.WebResults = r.data
				fmt.Println("  [Graph] Web search completed")
			case "kb":
				results.KBResults = r.data
				fmt.Println("  [Graph] Knowledge base search completed")
			case "local":
				results.LocalResults = r.data
				fmt.Println("  [Graph] Local file search completed")
			}
		}

		fmt.Println("  [Graph] All searches completed, preparing synthesis...")
		return results, nil
	}))

	// 节点 2：提示词输入准备节点
	// 将搜索结果转换为提示词模板需要的输入参数
	_ = graph.AddLambdaNode("prepare_prompt_input", compose.InvokableLambda(func(ctx context.Context, results *searchResults) (map[string]any, error) {
		return map[string]any{
			"query":         results.Query,        // 研究查询
			"web_results":   results.WebResults,   // 网页搜索结果
			"kb_results":    results.KBResults,    // 知识库搜索结果
			"local_results": results.LocalResults, // 本地文件搜索结果
		}, nil
	}))

	// 节点 3：应用综合报告提示词模板
	_ = graph.AddChatTemplateNode("prepare_prompt", synthesizePrompt)

	// 节点 4：模型综合节点
	// 模型的输出以流式方式传递
	_ = graph.AddChatModelNode("synthesize", cm)

	// 连接图节点
	_ = graph.AddEdge(compose.START, "parallel_search")          // 开始 -> 并行搜索
	_ = graph.AddEdge("parallel_search", "prepare_prompt_input") // 并行搜索 -> 提示词准备
	_ = graph.AddEdge("prepare_prompt_input", "prepare_prompt")  // 提示词准备 -> 提示词模板
	_ = graph.AddEdge("prepare_prompt", "synthesize")            // 提示词模板 -> 模型综合
	_ = graph.AddEdge("synthesize", compose.END)                 // 模型综合 -> 结束

	// 将图封装为流式工具（StreamableGraphTool）
	return graphtool.NewStreamableGraphTool[*ResearchInput, *schema.Message](
		graph,
		"research_topic", // 工具名称
		"Research a topic by querying multiple sources (web, knowledge base, local files) in parallel and synthesizing the results. Returns a streaming summary directly.", // 工具描述
	)
}

// main 函数是程序的入口点，演示多源并行研究工具的使用。
//
// 功能说明：
// 1. 创建多源研究工具
// 2. 创建绑定研究工具的 ResearchAssistant 代理
// 3. 配置 ReturnDirectly 使工具结果直接返回给用户
// 4. 执行构建微服务的查询并打印结果
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建多源研究工具
	researchTool, err := NewResearchTool(ctx)
	if err != nil {
		log.Fatalf("failed to create research tool: %v", err)
	}

	// 创建 ResearchAssistant 代理并绑定研究工具
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "ResearchAssistant",
		Description: "An assistant that can research topics using multiple sources",
		// 指令：当用户询问话题时，使用 research_topic 工具收集信息
		Instruction: `You are a helpful research assistant.
When the user asks about a topic or wants to learn something, use the research_topic tool to gather information from multiple sources.
The tool will stream the research results directly to the user.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{researchTool}, // 绑定研究工具
			},
			// 配置工具调用后直接返回结果
			// 研究工具的流式输出直接呈现给用户，无需模型再次处理
			ReturnDirectly: map[string]bool{
				"research_topic": true,
			},
		},
	})
	if err != nil {
		log.Fatalf("failed to create agent: %v", err)
	}

	// 创建 Runner 执行代理
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
	})

	// 定义研究查询
	query := "What are the best practices for building microservices?"

	// 执行查询
	iter := runner.Query(ctx, query)

	// 打印示例说明
	fmt.Println("=== Multi-Source Research Example (using compose.Graph + StreamableGraphTool) ===")
	fmt.Println()
	fmt.Println("This example demonstrates:")
	fmt.Println("1. StreamableGraphTool with compose.Graph")
	fmt.Println("2. Parallel search execution within a graph node")
	fmt.Println("3. Streaming output from ChatModel via ReturnDirectly")
	fmt.Println()

	// 处理并打印代理的响应事件
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatalf("error: %v", event.Err)
		}
		prints.Event(event)
	}
}
