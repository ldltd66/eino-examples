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
// 本示例演示了如何使用 InvokableGraphTool 将 eino 组合链（Chain）
// 封装为一个可被 AI 代理调用的工具（summarize_document）。
// 该工具能够对文档进行摘要总结，返回摘要内容、关键点和字数统计。
//
// 链（Chain）的处理流程：
// a. 输入预处理：提取文档内容和最大字数，设置默认值
// b. 提取关键点：使用提示词模板让模型从文档中提取关键点
// c. 中间转换：将模型输出（关键点）转换为提示词输入
// d. 生成摘要：根据关键点生成连贯的总结（约 max_words 字）
// e. 输出整理：组装摘要输出结构并统计字数
//
// 主要功能：
// 1. 创建一个文档摘要工具（summarize_document）
// 2. 将该工具绑定到 DocumentAssistant 代理
// 3. 通过代理运行文档摘要示例
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/prompt: 提示词模板
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具（Chain）
// - github.com/cloudwego/eino/schema: 消息定义
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/tool/graphtool: 图工具封装

package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/tool/graphtool"
)

// SummarizeInput 定义摘要工具的输入参数结构。
// 包含要摘要的文档文本和摘要的最大字数限制。
type SummarizeInput struct {
	Document string `json:"document" jsonschema_description:"The document text to summarize"`                         // 要摘要的文档文本
	MaxWords int    `json:"max_words" jsonschema_description:"Maximum number of words in the summary (default: 100)"` // 摘要的最大字数（默认 100）
}

// SummarizeOutput 定义摘要工具的输出结构。
// 包含生成的摘要、关键点和字数统计。
type SummarizeOutput struct {
	Summary   string   `json:"summary"`    // 生成的摘要文本
	KeyPoints []string `json:"key_points"` // 提取的关键点列表
	WordCount int      `json:"word_count"` // 摘要字数统计
}

// NewSummarizeTool 创建并返回文档摘要工具（summarize_document）。
//
// 功能说明：
// 使用 compose.Chain 构建一个两步式文档摘要链：
// 1. 提取关键点：模型从文档中提取主要关键点（编号列表）
// 2. 生成摘要：模型根据关键点生成连贯的摘要（约 max_words 字）
//
// 链的结构（Append 顺序）：
// Lambda(输入预处理) -> ChatTemplate(提取关键点) -> ChatModel
//
//	-> Lambda(中间转换) -> ChatTemplate(生成摘要) -> ChatModel
//	-> Lambda(输出整理)
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.InvokableTool: 可调用的文档摘要工具
//   - error: 创建过程中的错误
func NewSummarizeTool(ctx context.Context) (tool.InvokableTool, error) {
	// 创建聊天模型（用于链中的两次模型调用）
	cm := model.NewChatModel()

	// 提示词模板 1：提取文档关键点
	// 该模板指导模型从文档中提取主要关键点并返回编号列表
	extractKeyPointsPrompt := prompt.FromMessages(schema.FString,
		schema.SystemMessage(`You are an expert at extracting key points from documents.
Extract the main key points from the following document. Return them as a numbered list.
Be concise and focus on the most important information.`),
		schema.UserMessage(`Document:
{document}

Extract the key points:`))

	// 提示词模板 2：根据关键点生成摘要
	// 该模板指导模型基于关键点生成连贯、自然的摘要
	condenseSummaryPrompt := prompt.FromMessages(schema.FString,
		schema.SystemMessage(`You are an expert summarizer.
Given the key points below, create a coherent summary in approximately {max_words} words.
The summary should flow naturally and capture the essence of the original content.`),
		schema.UserMessage(`Key Points:
{key_points}

Create a summary in approximately {max_words} words:`))

	// 构建文档摘要链（Chain）
	// 链的输入类型为 *SummarizeInput，输出类型为 *SummarizeOutput
	fullChain := compose.NewChain[*SummarizeInput, *SummarizeOutput]()

	// 节点 1：输入预处理
	// 提取文档内容和最大字数，如果最大字数 <= 0 则使用默认值 100
	fullChain.
		AppendLambda(compose.InvokableLambda(func(ctx context.Context, input *SummarizeInput) (map[string]any, error) {
			maxWords := input.MaxWords
			if maxWords <= 0 {
				maxWords = 100 // 设置默认字数
			}
			// 构造提示词模板的输入参数
			return map[string]any{
				"document":  input.Document,
				"max_words": maxWords,
			}, nil
		})).

		// 节点 2：应用提取关键点提示词模板
		AppendChatTemplate(extractKeyPointsPrompt).

		// 节点 3：模型调用，从文档中提取关键点
		AppendChatModel(cm).

		// 节点 4：中间转换
		// 将模型输出的关键点内容转换为生成摘要提示词的输入
		AppendLambda(compose.InvokableLambda(func(ctx context.Context, msg *schema.Message) (map[string]any, error) {
			keyPointsContent := msg.Content
			return map[string]any{
				"key_points": keyPointsContent,
				"max_words":  100,
			}, nil
		})).

		// 节点 5：应用生成摘要提示词模板
		AppendChatTemplate(condenseSummaryPrompt).

		// 节点 6：模型调用，根据关键点生成摘要
		AppendChatModel(cm).

		// 节点 7：输出整理
		// 组装摘要输出结构，并统计字数
		AppendLambda(compose.InvokableLambda(func(ctx context.Context, msg *schema.Message) (*SummarizeOutput, error) {
			return &SummarizeOutput{
				Summary:   msg.Content,
				KeyPoints: []string{},
				WordCount: countWords(msg.Content), // 统计摘要字数
			}, nil
		}))

	// 将链封装为可调用的工具（InvokableGraphTool）
	return graphtool.NewInvokableGraphTool[*SummarizeInput, *SummarizeOutput](
		fullChain,
		"summarize_document", // 工具名称
		"Summarize a document by extracting key points and creating a coherent summary. Returns the summary, key points, and word count.", // 工具描述
	)
}

// countWords 统计字符串中的单词数量。
//
// 功能说明：
// 通过遍历字符，将连续的空白分隔的字符序列计为一个单词。
//
// 参数：
//   - s: 要统计的文本
//
// 返回值：
//   - int: 单词数量
func countWords(s string) int {
	words := 0
	inWord := false // 标记是否处于单词中间
	for _, r := range s {
		// 空白字符（空格、换行、制表符）表示单词边界
		if r == ' ' || r == '\n' || r == '\t' {
			inWord = false
		} else if !inWord {
			// 遇到非空白字符且之前不在单词中，表示新单词开始
			inWord = true
			words++
		}
	}
	return words
}

// main 函数是程序的入口点，演示文档摘要工具的使用。
//
// 功能说明：
// 1. 创建文档摘要工具
// 2. 创建绑定摘要工具的 DocumentAssistant 代理
// 3. 提交示例文档要求代理摘要
// 4. 打印代理的响应事件
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建文档摘要工具
	summarizeTool, err := NewSummarizeTool(ctx)
	if err != nil {
		log.Fatalf("failed to create summarize tool: %v", err)
	}

	// 创建 DocumentAssistant 代理并绑定摘要工具
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "DocumentAssistant",
		Description: "An assistant that can summarize documents",
		// 指令：当用户要求摘要文档时，使用 summarize_document 工具
		Instruction: `You are a helpful document assistant.
When the user provides a document or asks you to summarize something, use the summarize_document tool.
Always provide the full document text to the tool.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{summarizeTool}, // 绑定摘要工具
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

	// 定义示例文档（关于人工智能的多个领域的介绍）
	sampleDocument := `Artificial Intelligence (AI) has transformed numerous industries over the past decade. 
In healthcare, AI systems now assist doctors in diagnosing diseases by analyzing medical images with remarkable accuracy. 
Machine learning algorithms can detect patterns in X-rays and MRIs that might escape human observation.

In finance, AI-powered trading systems execute millions of transactions daily, analyzing market trends and making 
split-second decisions. Banks use AI for fraud detection, identifying suspicious patterns in transaction data.

The transportation sector has seen revolutionary changes with autonomous vehicles. Self-driving cars use 
computer vision and deep learning to navigate roads safely. Companies like Tesla, Waymo, and others are 
racing to perfect this technology.

However, AI also raises important ethical concerns. Issues of bias in AI systems, job displacement, 
and privacy concerns require careful consideration. As AI becomes more powerful, society must develop 
frameworks to ensure its responsible use.`

	// 构造查询：要求代理将文档摘要为约 50 字
	query := fmt.Sprintf("Please summarize this document in about 50 words:\n\n%s", sampleDocument)

	// 执行查询
	iter := runner.Query(ctx, query)

	// 打印示例标题
	fmt.Println("=== Document Summarization Example ===")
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
