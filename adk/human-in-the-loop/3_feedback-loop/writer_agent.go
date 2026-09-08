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
// 本文件构建"写作代理"（WriterAgent）——一个 LoopAgent 多代理循环：
// 1. 写入子代理（ChatModelAgent）：生成诗作；指令要求收到反馈时就按反馈修改，
//    且回复只能包含诗本身；输出通过 OutputKey="content_to_review" 写入会话，
//    供审查子代理读取。
// 2. 审查子代理（ReviewAgent，见 reviewer_agent.go）：读取 content_to_review，
//    触发人工审查中断，把用户反馈传回写入子代理。
// 二者在 LoopAgent 中往复循环：写诗 -> 审查 -> 反馈 -> 修改 -> 再审查……直到用户满意。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（ChatModelAgent、LoopAgent）
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// NewWriterAgent 创建并返回"写作代理"（写诗 + 人工审查组成的 LoopAgent）。
//
// 返回值：
//   - adk.Agent: 写作代理
func NewWriterAgent() adk.Agent {
	ctx := context.Background()

	// 写入子代理：生成/修改诗作，输出通过 OutputKey 写入会话
	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "WriterAgent",
		Description: "An agent that can write poems",
		Instruction: `You are an expert writer that can write poems. 
If feedback is received for the previous version of your poem, you need to modify the poem according to the feedback.
Your response should ALWAYS contain ONLY the poem, and nothing else.`,
		Model:     model.NewChatModel(),
		OutputKey: "content_to_review", // 写出到会话，供审查子代理读取
	})
	if err != nil {
		log.Fatal(fmt.Errorf("failed to create chatmodel: %w", err))
	}

	// 循环代理：写入子代理 + 审查子代理交替执行
	la, err := adk.NewLoopAgent(ctx, &adk.LoopAgentConfig{
		Name:        "Writer MultiAgent",
		Description: "An agent that can write poems",
		SubAgents: []adk.Agent{
			a, // 写诗子代理
			&ReviewAgent{AgentName: "ReviewerAgent", AgentDesc: "An agent that can review poems"}, // 审查子代理
		},
	})
	if err != nil {
		log.Fatal(fmt.Errorf("failed to create loopagent: %w", err))
	}

	return la
}
