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
// 本文件实现了一个基于 HTTP Server-Sent Events (SSE) 的 AI 代理服务。
// 该服务通过 HTTP 接口接收用户查询，将代理的实时响应通过 SSE 流式推送给客户端。
// 它是 eino ADK 中"将代理能力暴露为 Web 服务"的典型示例。
//
// 主要功能：
// 1. 创建一个 ChatModelAgent（SSEAgent），用于处理用户查询
// 2. 通过 HTTP GET /chat 接口接收用户查询（query 参数）
// 3. 使用 Server-Sent Events (SSE) 协议将代理的实时响应流式推送
// 4. 支持处理不同类型的代理事件：普通消息、流式消息块、工具调用、动作事件
// 5. 将代理的内部执行细节（如转移、中断、退出）编码为结构化事件
//
// SSE 事件类型（SSEEvent.Type）：
// - "message": 完整的普通消息
// - "message_stream": 流式消息块（文本内容分块推送）
// - "tool_result": 工具调用结果消息
// - "tool_result_chunk": 工具结果的流式分块
// - "tool_calls": 模型发起的工具调用
// - "action": 代理动作事件（transfer 转移 / interrupted 中断 / exit 退出）
// - "error": 错误信息
//
// 依赖关系：
// - github.com/cloudwego/hertz: 高性能 HTTP 框架（Web 服务器）
// - github.com/hertz-contrib/sse: SSE 服务端流扩展
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/schema: 消息定义
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/sse"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/model"
)

// SSEEvent 定义通过 SSE 推送给客户端的事件结构。
// 该结构将代理的各类事件统一编码为 JSON 格式，方便客户端解析。
//
// 字段说明：
//   - Type: 事件类型（message、stream_chunk、tool_calls、action、error 等）
//   - AgentName: 产生事件的代理名称
//   - RunPath: 代理执行的运行路径（用于调试和追踪）
//   - Content: 消息内容或事件描述
//   - ToolCalls: 模型发起的工具调用列表
//   - ActionType: 动作事件的类型（transfer 转移 / interrupted 中断 / exit 退出）
//   - Error: 错误信息
type SSEEvent struct {
	Type       string            `json:"type"`                  // 事件类型
	AgentName  string            `json:"agent_name,omitempty"`  // 代理名称
	RunPath    string            `json:"run_path,omitempty"`    // 运行路径
	Content    string            `json:"content,omitempty"`     // 内容
	ToolCalls  []schema.ToolCall `json:"tool_calls,omitempty"`  // 工具调用列表
	ActionType string            `json:"action_type,omitempty"` // 动作类型
	Error      string            `json:"error,omitempty"`       // 错误信息
}

// main 函数是程序的入口点，负责启动 HTTP SSE 服务。
//
// 功能说明：
// 1. 创建代理和 Runner
// 2. 配置 HTTP 服务器（默认绑定 127.0.0.1:8080，可通过 HOST 环境变量修改）
// 3. 注册 /chat 路由处理函数
// 4. 启动 HTTP 服务器并持续监听请求
//
// 服务用法示例：
//
//	curl -N 'http://127.0.0.1:8080/chat?query=tell me a short story'
//	（-N 参数表示禁用缓冲，实时显示 SSE 推送内容）
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建代理（SSEAgent）
	// 该代理负责处理用户的查询请求
	agent, err := createAgent(ctx)
	if err != nil {
		log.Fatalf("Failed to create agent: %v", err)
	}

	// 创建 Runner 执行代理
	// EnableStreaming 启用流式响应，使 SSE 可以推送实时内容
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
	})

	// 配置服务器监听地址
	// 优先使用 HOST 环境变量，默认使用 127.0.0.1（仅本机访问）
	host := os.Getenv("HOST")
	if host == "" {
		// 本示例无鉴权保护，默认仅允许本机访问以保证安全
		host = "127.0.0.1"
	}

	// 创建 Hertz HTTP 服务器
	h := server.Default(server.WithHostPorts(host + ":8080"))

	// 注册 /chat 路由
	// 客户端可通过 GET /chat?query=<问题> 进行查询
	h.GET("/chat", func(ctx context.Context, c *app.RequestContext) {
		handleChat(ctx, c, runner)
	})

	// 输出服务启动信息和使用方法
	log.Printf("Server starting on http://%s:8080", host)
	log.Printf("Try: curl -N 'http://%s:8080/chat?query=tell me a short story'", host)

	// 启动服务器并阻塞等待（Spin 会一直运行直到收到退出信号）
	h.Spin()
}

// createAgent 创建并返回用于 SSE 服务的代理。
//
// 功能说明：
// 创建一个简单的 ChatModelAgent，作为演示用途：
// - 代理名为 "SSEAgent"
// - 通过 SSE 协议响应客户端请求
// - 指令要求代理提供清晰简洁的回答
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 创建完成的代理
//   - error: 创建过程中的错误
func createAgent(ctx context.Context) (adk.Agent, error) {
	// 如需演示多代理场景，可在此添加子代理
	// 此处演示使用简单的 ChatModelAgent
	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "SSEAgent",
		Description: "An agent that responds via Server-Sent Events",
		Instruction: `You are a helpful assistant. Provide clear and concise responses to user queries.`,
		Model:       model.NewChatModel(),
		// 如需添加工具，可在此配置 ToolsConfig
	})
}

// formatRunPath 将代理的运行路径（RunPath）格式化为字符串。
// 运行路径记录了代理执行的层级和调用链，用于调试和追踪。
//
// 参数：
//   - runPath: 代理运行的步骤路径
//
// 返回值：
//   - string: 格式化后的路径字符串
func formatRunPath(runPath []adk.RunStep) string {
	return fmt.Sprintf("%v", runPath)
}

// handleChat 处理 HTTP 聊天请求，是 /chat 路由的核心处理函数。
//
// 功能说明：
// 1. 从请求参数中提取用户查询（query）
// 2. 校验查询参数是否合法（为空则返回 400 错误）
// 3. 使用 Runner 执行查询，获取事件流
// 4. 通过 SSE 流将代理事件实时推送给客户端
//
// 参数：
//   - ctx: 上下文
//   - c: Hertz 请求上下文
//   - runner: 代理执行器
//
// 返回值：无
func handleChat(ctx context.Context, c *app.RequestContext, runner *adk.Runner) {
	// 从 URL 查询参数中获取用户输入
	query := c.Query("query")

	// 校验查询参数：为空则返回 400 Bad Request
	if query == "" {
		c.JSON(consts.StatusBadRequest, map[string]string{
			"error": "query parameter is required",
		})
		return
	}

	log.Printf("Received query: %s", query)

	// 执行代理查询，获取事件迭代器
	iter := runner.Query(ctx, query)

	// 创建 SSE 流，用于向客户端推送事件
	s := sse.NewStream(c)

	// 确保请求结束时刷新缓冲区，将数据发送给客户端
	defer func(c *app.RequestContext) {
		_ = c.Flush()
	}(c)

	// 迭代处理代理产生的事件，实时推送给客户端
	for {
		event, ok := iter.Next()
		if !ok { // 事件流结束
			break
		}

		// 处理单个代理事件
		if err := processAgentEvent(ctx, s, event); err != nil {
			log.Printf("Error processing event: %v", err)
			break
		}
	}
}

// processAgentEvent 处理单个代理事件，将其转换为 SSE 事件并推送。
//
// 功能说明：
// 根据事件内容分派处理：
// 1. 错误事件：推送 error 类型 SSE 事件
// 2. 消息输出事件：调用 handleMessageOutput 处理（普通消息或流式消息）
// 3. 动作事件：调用 handleAction 处理（转移、中断、退出）
//
// 参数：
//   - ctx: 上下文
//   - s: SSE 流
//   - event: 代理产生的事件
//
// 返回值：
//   - error: 处理过程中的错误
func processAgentEvent(ctx context.Context, s *sse.Stream, event *adk.AgentEvent) error {
	// 处理错误事件
	if event.Err != nil {
		return sendSSEEvent(s, SSEEvent{
			Type:      "error",
			AgentName: event.AgentName,
			RunPath:   formatRunPath(event.RunPath),
			Error:     event.Err.Error(),
		})
	}

	// 处理消息输出事件（普通消息或流式消息）
	if event.Output != nil && event.Output.MessageOutput != nil {
		if err := handleMessageOutput(ctx, s, event); err != nil {
			return err
		}
	}

	// 处理动作事件（转移、中断、退出）
	if event.Action != nil {
		if err := handleAction(s, event); err != nil {
			return err
		}
	}

	return nil
}

// handleMessageOutput 处理代理的消息输出事件。
//
// 功能说明：
// 根据消息输出的形式分派处理：
// 1. 完整消息：调用 handleRegularMessage 处理（一次性推送完整消息）
// 2. 流式消息：调用 handleStreamingMessage 处理（分块推送消息内容）
//
// 参数：
//   - ctx: 上下文
//   - s: SSE 流
//   - event: 代理事件（包含消息输出）
//
// 返回值：
//   - error: 处理过程中的错误
func handleMessageOutput(ctx context.Context, s *sse.Stream, event *adk.AgentEvent) error {
	msgOutput := event.Output.MessageOutput

	// 完整消息输出：直接处理整个消息
	if msg := msgOutput.Message; msg != nil {
		return handleRegularMessage(s, event, msg)
	}

	// 流式消息输出：通过流式读取器逐块处理
	if stream := msgOutput.MessageStream; stream != nil {
		return handleStreamingMessage(ctx, s, event, stream)
	}

	return nil
}

// handleRegularMessage 处理一条完整（非流式）的消息输出并推送给客户端。
//
// 功能说明：
// 1. 根据消息角色判定事件类型（工具结果为 tool_result，其他为 message）
// 2. 如果消息包含工具调用，附加 ToolCalls 信息
// 3. 将事件以 SSE 格式推送
//
// 参数：
//   - s: SSE 流
//   - event: 代理事件
//   - msg: 完整的消息内容
//
// 返回值：
//   - error: 推送过程中的错误
func handleRegularMessage(s *sse.Stream, event *adk.AgentEvent, msg *schema.Message) error {
	// 根据消息角色确定事件类型
	eventType := "message"
	if msg.Role == schema.Tool { // 工具结果消息
		eventType = "tool_result"
	}

	// 构建 SSE 事件
	sseEvent := SSEEvent{
		Type:      eventType,
		AgentName: event.AgentName,
		RunPath:   formatRunPath(event.RunPath),
		Content:   msg.Content,
	}

	// 如果消息包含工具调用，附加到事件中
	if len(msg.ToolCalls) > 0 {
		sseEvent.ToolCalls = msg.ToolCalls
	}

	return sendSSEEvent(s, sseEvent)
}

// handleStreamingMessage 处理流式消息输出，将消息分块推送给客户端。
//
// 功能说明：
// 1. 从流式读取器中逐块读取消息
// 2. 文本块推送给客户端（message 或 tool_result_chunk 类型）
// 3. 工具调用块按 Index 分组缓存
// 4. 流结束后，将分组的工具调用片段合并为完整的工具调用推送
//
// 分组合并说明：
// 一个完整的工具调用可能被拆分为多个流式块（如参数分散在多块中），
// 通过 toolCall Index 标识归属，最后用 schema.ConcatMessages 合并。
//
// 参数：
//   - ctx: 上下文
//   - s: SSE 流
//   - event: 代理事件
//   - stream: 流式消息读取器
//
// 返回值：
//   - error: 处理过程中的错误
func handleStreamingMessage(ctx context.Context, s *sse.Stream, event *adk.AgentEvent, stream *schema.StreamReader[*schema.Message]) error {
	// toolCallsMap 用于按工具调用索引分组缓存流式块
	// key: 工具调用 Index；value: 该索引对应的消息片段列表
	toolCallsMap := make(map[int][]*schema.Message)

	// 逐块读取流式消息
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) { // 流结束
			break
		}
		if err != nil { // 流读取错误
			return sendSSEEvent(s, SSEEvent{
				Type:      "error",
				AgentName: event.AgentName,
				RunPath:   formatRunPath(event.RunPath),
				Error:     fmt.Sprintf("stream error: %v", err),
			})
		}

		// 处理文本内容块：直接推送给客户端
		if chunk.Content != "" {
			// 根据消息角色确定事件类型
			eventType := "stream_chunk"
			if chunk.Role == schema.Tool {
				eventType = "tool_result_chunk"
			}

			if err := sendSSEEvent(s, SSEEvent{
				Type:      eventType,
				AgentName: event.AgentName,
				RunPath:   formatRunPath(event.RunPath),
				Content:   chunk.Content,
			}); err != nil {
				return err
			}
		}

		// 处理工具调用块：按索引缓存，等待合并
		if len(chunk.ToolCalls) > 0 {
			for _, tc := range chunk.ToolCalls {
				// 仅有 Index 的工具调用才需要合并（无 Index 的为完整调用）
				if tc.Index != nil {
					// 将工具调用块按索引追加到分组
					toolCallsMap[*tc.Index] = append(toolCallsMap[*tc.Index], &schema.Message{
						Role: chunk.Role,
						ToolCalls: []schema.ToolCall{
							{
								ID:    tc.ID,
								Type:  tc.Type,
								Index: tc.Index,
								Function: schema.FunctionCall{
									Name:      tc.Function.Name,
									Arguments: tc.Function.Arguments,
								},
							},
						},
					})
				}
			}
		}
	}

	// 流结束后，合并分组的工具调用并推送
	for _, msgs := range toolCallsMap {
		// 将同一索引下的多个消息片段合并成完整的工具调用
		concatenatedMsg, err := schema.ConcatMessages(msgs)
		if err != nil {
			return err
		}

		// 推送合并后的完整工具调用
		if err := sendSSEEvent(s, SSEEvent{
			Type:      "tool_calls",
			AgentName: event.AgentName,
			RunPath:   formatRunPath(event.RunPath),
			ToolCalls: concatenatedMsg.ToolCalls,
		}); err != nil {
			return err
		}
	}

	return nil
}

// handleAction 处理代理的动作事件（Action）。
// 动作事件描述了代理执行流程中的关键行为变化。
//
// 功能说明：
// 支持处理三类动作：
// 1. TransferToAgent（代理转移）：代理将任务转移给其他代理执行
// 2. Interrupted（对话中断）：代理等待用户响应的中断状态
// 3. Exit（执行退出）：代理执行完成，退出流程
//
// 参数：
//   - s: SSE 流
//   - event: 代理事件（包含动作信息）
//
// 返回值：
//   - error: 处理过程中的错误
func handleAction(s *sse.Stream, event *adk.AgentEvent) error {
	action := event.Action

	// 处理代理转移动作：代理将任务交给另一个子代理处理
	if action.TransferToAgent != nil {
		return sendSSEEvent(s, SSEEvent{
			Type:       "action",
			AgentName:  event.AgentName,
			RunPath:    formatRunPath(event.RunPath),
			ActionType: "transfer",
			Content:    fmt.Sprintf("Transfer to agent: %s", action.TransferToAgent.DestAgentName),
		})
	}

	// 处理中断动作：代理等待用户提供更多信息
	if action.Interrupted != nil {
		// 遍历所有中断上下文，逐个推送
		for _, ic := range action.Interrupted.InterruptContexts {
			// 提取中断信息内容
			content := fmt.Sprintf("%v", ic.Info)
			// 如果中断信息实现了 Stringer 接口，使用其格式化结果
			if stringer, ok := ic.Info.(fmt.Stringer); ok {
				content = stringer.String()
			}

			if err := sendSSEEvent(s, SSEEvent{
				Type:       "action",
				AgentName:  event.AgentName,
				RunPath:    formatRunPath(event.RunPath),
				ActionType: "interrupted",
				Content:    content,
			}); err != nil {
				return err
			}
		}
	}

	// 处理退出动作：代理执行完成
	if action.Exit {
		return sendSSEEvent(s, SSEEvent{
			Type:       "action",
			AgentName:  event.AgentName,
			RunPath:    formatRunPath(event.RunPath),
			ActionType: "exit",
			Content:    "Agent execution completed",
		})
	}

	return nil
}

// sendSSEEvent 将 SSEEvent 序列化为 JSON 并通过 SSE 流推送给客户端。
//
// 功能说明：
// 1. 将事件结构体编码为 JSON 格式
// 2. 通过 SSE 流的 Publish 方法推送给客户端
//
// 参数：
//   - s: SSE 流
//   - event: 要推送的 SSE 事件
//
// 返回值：
//   - error: JSON 序列化或推送过程中的错误
func sendSSEEvent(s *sse.Stream, event SSEEvent) error {
	// 将事件序列化为 JSON
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal SSE event: %w", err)
	}

	// 推送事件到 SSE 流
	return s.Publish(&sse.Event{
		Data: data,
	})
}
