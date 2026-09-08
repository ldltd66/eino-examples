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
// 本文件实现"网络搜索代理"（WebSearchAgent）：
// 挂载 DuckDuckGo 文本搜索工具，用于在 deep 代理执行计划时提供网络检索能力。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/tool/duckduckgo/v2: DuckDuckGo 搜索工具
// - github.com/cloudwego/eino/adk、compose: ADK 与工具节点配置
// - github.com/cloudwego/eino-examples/adk/multiagent/deep/utils: ChatModel 工厂
package agents

import (
	"context"

	"github.com/cloudwego/eino-ext/components/tool/duckduckgo/v2"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/multiagent/deep/utils"
)

// NewWebSearchAgent 创建网络搜索代理：使用默认 ChatModel，
// 挂载 DuckDuckGo 搜索工具，最多 10 轮。
func NewWebSearchAgent(ctx context.Context) (adk.Agent, error) {
	cm, err := utils.NewChatModel(ctx)
	if err != nil {
		return nil, err
	}

	// 构造 DuckDuckGo 搜索工具
	searchTool, err := duckduckgo.NewTextSearchTool(ctx, &duckduckgo.Config{})
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "WebSearchAgent",
		Description: "WebSearchAgent utilizes the ReAct model to analyze input information and accomplish tasks using web search tools.",
		Model:       cm,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{searchTool},
			},
		},
		MaxIterations: 10,
	})
}
