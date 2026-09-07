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
// 本文件构建"Agentic Research Assistant"（自主研究助手）代理。
// 代理综合运用以下能力：
// 1. AgenticModel（agenticark / agenticopenai）提供服务端工具（如 web_search）与思考/推理能力；
// 2. 本地工具 buildTools 提供 load_research_brief（加载研究简报）与 score_evidence（给证据打分）；
// 3. 文件系统中间件（local backend + filesystem middleware）让代理可以把研究报告写入本地磁盘；
// 4. MaxIterations=8 限制代理最多执行 8 次"模型-工具"循环。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/adk/backend/local: 本地文件系统后端
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/middlewares/filesystem: 文件系统工具中间件
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 消息结构（AgenticMessage）
package main

import (
	"context"
	"fmt"

	localbackend "github.com/cloudwego/eino-ext/adk/backend/local"
	"github.com/cloudwego/eino/adk"
	fsmiddleware "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// newResearchAssistant 创建并返回一个专门用于生成"有证据支撑的研究报告"的类型化代理。
//
// 构建流程：
// 1. 创建 AgenticModel（按环境变量 AGENTIC_MODEL_PROVIDER 选择 ARK 或 OpenAI 实现）；
// 2. 构建本地工具（load_research_brief、score_evidence）；
// 3. 创建本地文件系统后端与文件系统中间件（把 write_file / read_file 等工具暴露给模型）；
// 4. 组装类型化 ChatModelAgent，绑定工具与中间件，限制最多 8 轮迭代。
//
// 参数：
//   - ctx: 上下文
//   - reportPath: 研究报告最终保存的文件路径（写入指令中）
//
// 返回值：
//   - adk.TypedAgent[*schema.AgenticMessage]: 类型化代理（消息类型为 AgenticMessage）
//   - error: 创建过程中的错误
func newResearchAssistant(ctx context.Context, reportPath string) (adk.TypedAgent[*schema.AgenticMessage], error) {
	// 1. 创建 AgenticModel（支持服务端工具与思考能力）
	agenticModel, err := newAgenticModel(ctx)
	if err != nil {
		return nil, fmt.Errorf("create agentic model: %w", err)
	}

	// 2. 构建本地工具
	tools, err := buildTools(reportPath)
	if err != nil {
		return nil, fmt.Errorf("build tools: %w", err)
	}

	// 3. 创建本地文件系统后端（基于当前工作目录）
	fsBackend, err := localbackend.NewBackend(ctx, &localbackend.Config{})
	if err != nil {
		return nil, fmt.Errorf("create filesystem backend: %w", err)
	}

	// 4. 创建文件系统中间件（类型化版本，消息类型为 AgenticMessage）
	fsMiddleware, err := fsmiddleware.NewTyped[*schema.AgenticMessage](ctx, &fsmiddleware.MiddlewareConfig{
		Backend: fsBackend,
	})
	if err != nil {
		return nil, fmt.Errorf("create filesystem middleware: %w", err)
	}

	// 5. 组装类型化代理：绑定 AgenticModel、工具、文件系统中间件，限制最多 8 轮迭代
	agent, err := adk.NewTypedChatModelAgent[*schema.AgenticMessage](ctx, &adk.TypedChatModelAgentConfig[*schema.AgenticMessage]{
		Name:        "AgenticResearchAssistant",
		Description: "Creates an evidence-backed research report with server search, local tools, and filesystem middleware.",
		Instruction: agentInstruction(reportPath), // 指令包含报告保存路径要求
		Model:       agenticModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: tools, // 本地工具
			},
		},
		Handlers: []adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage]{
			fsMiddleware, // 文件系统工具中间件
		},
		MaxIterations: 8,
	})
	if err != nil {
		return nil, fmt.Errorf("create agent: %w", err)
	}

	return agent, nil
}
