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

// Package main 演示了如何在 ReAct Agent 运行过程中"动态"地修改调用大模型的参数。
//
// 核心思路：
//  1. 将 ReAct Agent 作为子图嵌入到父图（parentGraph）中
//  2. 父图通过 WithGenLocalState 维护一个跨 ReAct 迭代共享的动态状态 dynamic.State
//  3. 用一个包装模型 dynamic.ChatModel 包裹真实的 ARK 模型
//  4. 每次大模型调用前，包装模型会通过 compose.ProcessState 读取当前迭代次数，
//     再由 GetOptionFunc 根据迭代次数动态生成模型参数
//
// 动态参数示例（getDynamicOptions 实现）：
// - 第 0 次迭代：开启思考模式（thinking）并允许调用工具
// - 第 1 次迭代起：关闭思考模式，并强制禁止调用工具，逼模型直接给出最终答案
//
// 这样可以在 ReAct 的不同阶段动态调整模型行为，例如：
// 避免模型在获得工具结果后继续无意义地调用工具。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
	arkModel "github.com/volcengine/volcengine-go-sdk/service/arkruntime/model"

	"github.com/cloudwego/eino-examples/components/model/httptransport"
	"github.com/cloudwego/eino-examples/flow/agent/react/dynamic_option_example/dynamic"
	"github.com/cloudwego/eino-examples/flow/agent/react/tools"
	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	arkApiKey := os.Getenv("ARK_API_KEY")
	arkModelName := os.Getenv("ARK_MODEL_NAME")

	ctx := context.Background()

	// Create HTTP client with curl-style logging for debugging HTTP requests
	// 创建带 curl 风格日志的 HTTP 客户端，便于调试大模型 HTTP 请求。
	// 会以 curl 命令的格式打印每次请求，并自动脱敏部分 Header。
	client := &http.Client{Transport: httptransport.NewCurlRT(
		http.DefaultTransport,
		httptransport.WithLogger(log.Default()),
		httptransport.WithCtxLogger(httptransport.IDCtxLogger{L: log.Default()}),
		httptransport.WithPrintAuth(false),
		httptransport.WithMaskHeaders([]string{"X-API-KEY", "API-KEY"}),
		httptransport.WithStreamLogging(true),
		httptransport.WithMaxStreamLogBytes(8192),
	)}

	// Create Ark ChatModel with custom HTTP client
	// 使用自定义 HTTP 客户端创建 ARK 聊天模型
	config := &ark.ChatModelConfig{
		APIKey:     arkApiKey,
		Model:      arkModelName,
		HTTPClient: client,
	}
	arkChatModel, err := ark.NewChatModel(ctx, config)
	if err != nil {
		logs.Errorf("failed to create chat model: %v", err)
		return
	}

	restaurantTool := tools.GetRestaurantTool()
	dishTool := tools.GetDishTool()

	persona := `# Character:
你是一个帮助用户推荐餐厅和菜品的助手，根据用户的需要，查询餐厅信息并推荐，查询餐厅的菜品并推荐。
`

	// Wrap the ChatModel with dynamic.ChatModel to enable dynamic option modification.
	// The GetOptionFunc will be called before each ChatModel.Generate() call,
	// allowing us to modify options based on the current iteration state.
	// 用 dynamic.ChatModel 包装真实模型，开启动态参数修改能力。
	// GetOptionFunc 会在每次 Generate() 调用前被触发，根据当前迭代状态修改模型参数。
	dynamicModel := &dynamic.ChatModel{
		Model:         arkChatModel,
		GetOptionFunc: getDynamicOptions,
	}

	// Create ReAct agent with the dynamic model
	// 使用动态模型创建 ReAct Agent
	rAgent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: dynamicModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: []tool.BaseTool{restaurantTool, dishTool},
		},
	})
	if err != nil {
		logs.Errorf("failed to create agent: %v", err)
		return
	}

	// Create a parent graph that wraps the ReAct agent.
	// This parent graph provides the local state (dynamic.State) that persists
	// across ReAct loop iterations. The state is accessed via compose.ProcessState
	// inside the dynamic.ChatModel wrapper.
	// 创建包裹 ReAct Agent 的父图。
	// 父图通过 WithGenLocalState 提供了跨 ReAct 各轮迭代持久化的本地状态（dynamic.State），
	// dynamic.ChatModel 包装层通过 compose.ProcessState 访问该状态。
	parentGraph := compose.NewGraph[[]*schema.Message, *schema.Message](
		compose.WithGenLocalState(func(ctx context.Context) *dynamic.State {
			return dynamic.NewState()
		}),
	)

	// Export the ReAct agent as a sub-graph and add it to the parent graph
	// 将 ReAct Agent 导出为子图并添加到父图中
	agentGraph, agentOpts := rAgent.ExportGraph()
	err = parentGraph.AddGraphNode("react_agent", agentGraph, agentOpts...)
	if err != nil {
		logs.Errorf("failed to add graph node: %v", err)
		return
	}
	// 连接父图的起点和终点到子图节点
	_ = parentGraph.AddEdge(compose.START, "react_agent")
	_ = parentGraph.AddEdge("react_agent", compose.END)

	runnable, err := parentGraph.Compile(ctx, compose.WithGraphName("DynamicOptionReactAgent"))
	if err != nil {
		logs.Errorf("failed to compile graph: %v", err)
		return
	}

	// 构造系统提示词（人设）和用户问题
	messages := []*schema.Message{
		{
			Role:    schema.System,
			Content: persona,
		},
		{
			Role:    schema.User,
			Content: "我在北京，给我推荐一些菜，需要有口味辣一点的菜，至少推荐有 2 家餐厅",
		},
	}

	// Create MessageFuture to observe intermediate results (reasoning, tool calls, tool results).
	// This allows us to print the agent's thought process in real-time.
	// 创建 MessageFuture 以实时观测 Agent 的中间结果（推理、工具调用、工具结果），
	// 使我们可以实时打印 Agent 的思考过程。
	msgFutureOpt, msgFuture := react.WithMessageFuture()

	// Process MessageFuture in a separate goroutine to print intermediate results
	// 在独立的 goroutine 中处理 MessageFuture，实时打印中间结果
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		processMessageFuture(msgFuture)
	}()

	// Use Invoke instead of Stream. The MessageFuture still provides streaming
	// access to intermediate messages even when using Invoke.
	// Note: DesignateNode is used to pass the option to the specific sub-graph node.
	// 这里使用 Invoke 而非 Stream。即使使用 Invoke，MessageFuture 仍然能提供
	// 中间消息的流式访问。
	// 注意：DesignateNode 用于将选项精确传递给指定的子图节点（react_agent）。
	_, err = runnable.Invoke(ctx, messages, agent.GetComposeOptions(msgFutureOpt)[0].DesignateNode("react_agent"))
	if err != nil {
		logs.Errorf("failed to invoke: %v", err)
		return
	}

	wg.Wait()
	fmt.Printf("\n==================== Finished ====================\n")
}

// processMessageFuture reads from the MessageFuture and prints intermediate results.
// Each iteration of the ReAct loop produces multiple message streams:
// - Assistant message with reasoning and tool calls
// - Tool result messages
// - Final assistant message with the answer
// processMessageFuture 从 MessageFuture 读取并打印中间结果。
// ReAct 循环的每一次迭代会产生多条消息流：
//   - 包含推理内容和工具调用的助手消息
//   - 工具结果消息
//   - 最终回答的助手消息
//
// 参数:
//   - msgFuture: MessageFuture 实例，用于迭代获取各条消息流
func processMessageFuture(msgFuture react.MessageFuture) {
	// 迭代获取每一条消息流
	iter := msgFuture.GetMessageStreams()
	for {
		sr, ok, err := iter.Next()
		if err != nil {
			logs.Errorf("failed to get next message stream: %v", err)
			return
		}
		if !ok {
			break
		}

		// Accumulate streaming chunks into complete content
		// 各类内容的累积器：推理内容、正文内容、工具调用、工具结果
		var reasoningBuilder strings.Builder
		var contentBuilder strings.Builder
		toolCallsMap := make(map[int]*strings.Builder) // 工具调用按 Index 索引，分片累加参数
		toolCallNames := make(map[int]string)          // 工具调用名称
		var toolResult *struct {
			name    string
			content string
		}

		// Read all chunks from the stream
		// 读取该条消息流中的所有分片
		for {
			msg, err := sr.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				logs.Errorf("failed to recv from message stream: %v", err)
				return
			}

			// Accumulate reasoning content (thinking process)
			// 累积推理内容（模型的思考过程）
			if msg.ReasoningContent != "" {
				reasoningBuilder.WriteString(msg.ReasoningContent)
			}

			// Accumulate tool calls (function name and arguments come in separate chunks)
			// 累积工具调用（函数名称和参数可能分散在多个分片中）
			if len(msg.ToolCalls) > 0 {
				for _, tc := range msg.ToolCalls {
					idx := 0
					if tc.Index != nil {
						idx = *tc.Index
					}
					// 为每个工具调用索引创建独立的累积器
					if _, exists := toolCallsMap[idx]; !exists {
						toolCallsMap[idx] = &strings.Builder{}
					}
					if tc.Function.Name != "" {
						toolCallNames[idx] = tc.Function.Name
					}
					toolCallsMap[idx].WriteString(tc.Function.Arguments)
				}
			}

			// Capture tool result
			// 捕获工具执行结果
			if msg.Role == schema.Tool && msg.Content != "" {
				toolResult = &struct {
					name    string
					content string
				}{
					name:    msg.ToolName,
					content: msg.Content,
				}
			}

			// Accumulate assistant content (final answer)
			// 累积助手正文内容（通常是最终回答）
			if msg.Role == schema.Assistant && msg.Content != "" {
				contentBuilder.WriteString(msg.Content)
			}
		}

		// Print accumulated content
		// 打印累积的内容：分别展示推理、工具调用、工具结果、最终回答
		if reasoningBuilder.Len() > 0 {
			fmt.Printf("\n[Reasoning]\n%s\n", reasoningBuilder.String())
		}

		if len(toolCallsMap) > 0 {
			for idx := 0; idx < len(toolCallsMap); idx++ {
				if builder, exists := toolCallsMap[idx]; exists {
					name := toolCallNames[idx]
					fmt.Printf("\n[ToolCall] %s(%s)\n", name, builder.String())
				}
			}
		}

		if toolResult != nil {
			fmt.Printf("\n[ToolResult] %s:\n%s\n", toolResult.name, truncateString(toolResult.content, 300))
		}

		// 只有当没有工具调用时，正文内容才视为最终回答（避免把推理阶段的正文误当答案）
		if contentBuilder.Len() > 0 && len(toolCallsMap) == 0 {
			fmt.Printf("\n[FinalAnswer]\n%s\n", contentBuilder.String())
		}
	}
}

// truncateString 将字符串截断到指定字节长度并追加省略号。
// 参数:
//   - s: 原始字符串
//   - maxLen: 最大字节数
//
// 返回值: 截断后的字符串
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// getDynamicOptions is called before each ChatModel.Generate() call.
// It demonstrates how to dynamically modify options based on the current iteration:
// - Iteration 0: Enable thinking mode, allow tool calls
// - Iteration 1+: Disable thinking mode, forbid tool calls to force final answer
// getDynamicOptions 在每次 ChatModel.Generate() 调用前被触发。
// 它演示了如何根据当前 ReAct 迭代次数动态修改模型参数：
//   - 第 0 次迭代: 开启思考模式，允许调用工具
//   - 第 1 次迭代起: 关闭思考模式，禁止调用工具，强制模型直接给出最终答案
//
// 参数:
//   - ctx: 上下文
//   - input: 本次要发送给模型的消息
//   - state: 当前迭代状态（来自父图的本地状态，可被修改）
//
// 返回值: 本次模型调用要应用的参数列表
func getDynamicOptions(ctx context.Context, input []*schema.Message, state *dynamic.State) []model.Option {
	var opts []model.Option

	fmt.Printf("\n--- [DynamicOption] Preparing options for iteration %d ---\n", state.Iteration)

	// Control thinking mode based on iteration
	// 根据迭代次数控制思考模式：从第 1 次迭代开始关闭思考模式
	if state.Iteration >= 1 {
		fmt.Printf("  -> Disabling thinking mode\n")
		opts = append(opts, ark.WithThinking(&arkModel.Thinking{
			Type: arkModel.ThinkingTypeDisabled,
		}))
	} else {
		fmt.Printf("  -> Thinking mode enabled (first iteration)\n")
	}

	// Control tool choice based on iteration
	// After the first iteration, forbid tool calls to force the model to give a final answer
	// 根据迭代次数控制工具选择：
	// 第 1 次迭代之后禁止调用工具（tool_choice=forbidden），迫使模型给出最终答案
	if state.Iteration >= 1 {
		fmt.Printf("  -> Forcing final answer (tool_choice=forbidden)\n")
		opts = append(opts, model.WithToolChoice(schema.ToolChoiceForbidden))
		opts = append(opts, model.WithTools([]*schema.ToolInfo{}))
	} else {
		// 第 0 次迭代：允许调用工具
		fmt.Printf("  -> Tool choice: auto\n")
		opts = append(opts, model.WithToolChoice(schema.ToolChoiceAllowed))
		// Re-bind tools for the first iteration
		// 为第一次迭代重新绑定工具信息
		restaurantTool := tools.GetRestaurantTool()
		dishTool := tools.GetDishTool()
		info1, _ := restaurantTool.Info(ctx)
		info2, _ := dishTool.Info(ctx)
		opts = append(opts, model.WithTools([]*schema.ToolInfo{info1, info2}))
	}

	return opts
}
