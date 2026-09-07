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
// 本文件定义了一个图书推荐代理（BookRecommender Agent）。
// 该代理是一个 ChatModelAgent，通过配置指令和工具来提供图书推荐服务。
// 代理会解析用户的请求，使用"search_book"工具来查找相关书籍，
// 并在必要时使用"ask_for_clarification"工具向用户询问缺少的信息。
//
// 主要功能：
// 1. 创建图书推荐代理（BookRecommender）
// 2. 配置代理的指令，指导其如何推荐图书
// 3. 绑定两个工具：图书搜索工具和澄清询问工具
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建

package subagents

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// NewBookRecommendAgent 创建并返回一个图书推荐代理。
//
// 功能说明：
// 创建一个 ChatModelAgent 类型的图书推荐代理，代理具备以下能力：
// 1. 理解用户对图书的需求（如类型、篇幅、评分偏好）
// 2. 使用"search_book"工具搜索匹配的书籍
// 3. 在信息不足时使用"ask_for_clarification"工具向用户提问
// 4. 向用户呈现最终的推荐结果
//
// 参数：
//   - 无
//
// 返回值：
//   - adk.Agent: 配置完成的图书推荐代理
//
// 注意：该方法内部使用全局默认模型（model.NewChatModel()），
// 模型基于环境变量 OpenAI 配置进行初始化。
func NewBookRecommendAgent() adk.Agent {
	// 创建背景上下文
	ctx := context.Background()

	// 创建 ChatModelAgent 图书推荐代理
	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		// 代理名称，作为唯一标识符
		Name: "BookRecommender",
		// 代理描述，说明其功能用途
		Description: "An agent that can recommend books",
		// 代理指令，指导模型如何执行图书推荐任务
		Instruction: `You are an expert book recommender.
Based on the user's request, use the "search_book" tool to find relevant books. Finally, present the results to the user.`,
		// 绑定聊天模型
		Model: model.NewChatModel(),
		// 配置代理可使用的工具
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 绑定图书搜索工具和澄清询问工具
				Tools: []tool.BaseTool{NewBookRecommender(), NewAskForClarificationTool()},
			},
		},
	})
	if err != nil {
		// 创建失败时，包装错误信息并终止程序
		log.Fatal(fmt.Errorf("failed to create chatmodel: %w", err))
	}

	return a
}
