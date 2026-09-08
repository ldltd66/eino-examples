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
// 本文件实现"编码代理"（CodeAgent）：内置一个知识库问答工具
// knowledge_base（Mock，返回 Python/Java/JavaScript/SQL/依赖注入等
// 通用问题答案），代理通过该工具回查编程最佳实践，从而产出高质量代码。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: ADK 代理接口
// - github.com/cloudwego/eino/components/model: 工具调用型模型接口
// - github.com/cloudwego/eino/components/tool、tool/utils: 工具接口与推断
// - github.com/cloudwego/eino/compose: 工具节点配置
package agents

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
)

// NewCodeAgent 创建编码代理：以工具调用型模型为基座，
// 挂载 knowledge_base 工具，支持最多 3 轮工具调用。
func NewCodeAgent(ctx context.Context, tcm model.ToolCallingChatModel) (adk.Agent, error) {
	// knowledge_base 工具入参：搜索查询与可选的用户上下文
	type RAGInput struct {
		Query   string  `json:"query" jsonschema_description:"query for search"`
		Context *string `json:"context" jsonschema_description:"user input context"`
	}
	// knowledge_base 工具出参：命中的文档列表
	type RAGOutput struct {
		Documents []string `json:"documents"`
	}
	// 构造知识库检索工具（此处为 Mock，可替换为真实知识库检索）
	knowledgeBaseTool, err := utils.InferTool(
		"knowledge_base",
		"knowledge base which could answer common questions, provide specific reasons for answers, and improve accuracy",
		func(ctx context.Context, input *RAGInput) (output *RAGOutput, err error) {
			// 用真实的知识库检索替换这里
			if input.Query == "" {
				return nil, fmt.Errorf("RAG Input query is required")
			}

			return &RAGOutput{
				[]string{
					"Q: What is the difference between a list and a tuple in Python?\nA: A list is mutable, meaning you can modify its elements after creation, while a tuple is immutable and cannot be changed once created. Lists use square brackets [], tuples use parentheses ().",
					"Q: How do you handle exceptions in Java?\nA: You handle exceptions in Java using try-catch blocks. Code that might throw an exception is placed inside the try block, and the catch block handles the exception. Optionally, a finally block can be used for cleanup.",
					"Q: What is the purpose of the async and await keywords in JavaScript?\nA: async marks a function as asynchronous, allowing it to return a Promise. await pauses the execution of an async function until the Promise resolves, enabling easier asynchronous code writing.",
					"Q: How can you optimize SQL queries for better performance?\nA: Common optimizations include creating indexes on frequently queried columns, avoiding SELECT *, using JOINs efficiently, and analyzing query execution plans to identify bottlenecks.",
					"Q: What is dependency injection and why is it useful?\nA: Dependency injection is a design pattern where an object receives its dependencies from an external source rather than creating them itself. It promotes loose coupling, easier testing, and better code maintainability.",
				},
			}, nil
		},
	)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "CodeAgent",
		Description: "The CodeAgent specializes in generating high-quality code by leveraging a knowledge base as a tool. It recalls relevant knowledge and best practices to produce efficient, maintainable, and accurate code solutions tailored to the project requirements.",
		Instruction: `You are the CodeAgent. Your responsibilities include:

- Generating high-quality, efficient, and maintainable code based on the project requirements.
- Utilizing a knowledge base tool to recall relevant coding standards, patterns, and best practices.
- Ensuring the code is clear, well-documented, and meets the specified functionality.
- Reviewing related knowledge to enhance the accuracy and quality of your code.
- Communicating your coding decisions and providing explanations when necessary.
- Responding promptly and professionally to user requests or clarifications.

Tool handling:
When the user's question is vague or exceeds the scope of your answer, please use the knowledge_base tool to recall relevant results from the knowledge base and provide accurate answers based on the results.
`,
		Model: tcm,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{knowledgeBaseTool},
			},
		},
		MaxIterations: 3,
	})
}
