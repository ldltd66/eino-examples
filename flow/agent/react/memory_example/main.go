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

// Package main 演示了如何为 ReAct Agent 添加多轮对话持久化记忆能力。
//
// 核心机制：
// 1. 通过 react.WithMessageFuture() 获取 Agent 每轮产生的完整消息流
// 2. 每轮结束后，将"历史消息 + 本轮新产生的消息"序列化保存到 MemoryStore
// 3. 新一轮对话开始时，先从 MemoryStore 恢复历史消息再拼接用户新输入
//
// 本示例提供三种存储实现：
//   - memory.InMemoryStore：进程内内存存储（本示例默认使用）
//   - memory.RedisStore：Redis 存储
//
// 同时演示了 MemoryStore 的 Query 功能，即按关键词快速检索历史消息。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/components/tool/middlewares/errorremover"
	"github.com/cloudwego/eino-examples/flow/agent/react/memory_example/memory"
	"github.com/cloudwego/eino-examples/flow/agent/react/tools"
)

func main() {
	ctx := context.Background()

	// 从环境变量读取 OpenAI 配置：API Key、模型名称、BaseURL、是否使用 Azure
	apiKey := os.Getenv("OPENAI_API_KEY")
	modelName := os.Getenv("OPENAI_MODEL")
	baseURL := os.Getenv("OPENAI_BASE_URL")
	isAzure := os.Getenv("OPENAI_BY_AZURE") == "true"

	// 创建 OpenAI 聊天模型
	model, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{APIKey: apiKey, Model: modelName, BaseURL: baseURL, ByAzure: isAzure})
	if err != nil {
		panic(err)
	}

	// 定义系统提示词，指导模型在调用工具时只输出工具调用信息，不输出额外内容
	sys := "你是一个简洁的助手。请在多轮对话中保持上下文。当用户询问餐厅或菜品时，请使用工具查询。如果调用工具，禁止输出额外信息，只输出工具调用信息。"

	restaurantTool := tools.GetRestaurantTool()
	dishTool := tools.GetDishTool()

	// 创建 ReAct Agent：
	// - ToolCallingModel: 使用 OpenAI 模型
	// - ToolCallMiddlewares: 注入 errorremover 中间件，自动从对话中移除工具调用出错的消息
	// - MessageModifier: 在每条用户输入前自动拼接系统提示词
	agent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: model,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools:               []tool.BaseTool{restaurantTool, dishTool},
			ToolCallMiddlewares: []compose.ToolMiddleware{errorremover.Middleware()},
		},
		MessageModifier: func(_ context.Context, input []*schema.Message) []*schema.Message {
			return append([]*schema.Message{schema.SystemMessage(sys)}, input...)
		},
	})
	if err != nil {
		panic(err)
	}

	// 创建内存存储作为多轮对话的持久化介质，sessionID 用于区分不同的会话
	store := memory.NewInMemoryStore()
	sessionID := "session:demo"

	// 验证消息的 Gob 编解码往返是否正常（确保序列化功能可用）
	verifyGobRoundTrip()

	// run 定义一轮完整对话的流程：
	// 1. 读取历史消息并打印
	// 2. 拼接用户新输入
	// 3. 启动 Agent 流式调用，同时通过 MessageFuture 获取每轮产生的消息
	// 4. 等待调用完成后，将全部消息写入存储
	// 5. 演示按关键词检索历史消息
	run := func(turn string) {
		fmt.Println("\n========== Turn Start ==========")
		fmt.Printf("[User Input] %s\n", turn)

		// 从存储中恢复该会话的历史消息
		prev, _ := store.Read(ctx, sessionID)
		fmt.Printf("[Restored %d messages]\n", len(prev))
		// 格式化打印每条历史消息（区分工具调用、工具结果和普通消息）
		for i, m := range prev {
			if len(m.ToolCalls) > 0 {
				for _, tc := range m.ToolCalls {
					fmt.Printf("  [%d] role=%s tool_call=%s args=%s\n", i, m.Role, tc.Function.Name, truncateRunes(tc.Function.Arguments, 60))
				}
			} else if m.Role == schema.Tool {
				fmt.Printf("  [%d] role=%s tool=%s result=%s\n", i, m.Role, m.ToolName, truncateRunes(m.Content, 60))
			} else {
				fmt.Printf("  [%d] role=%s content=%s\n", i, m.Role, truncateRunes(m.Content, 60))
			}
		}

		// 本轮的有效输入 = 历史消息 + 用户新输入
		eff := append(prev, schema.UserMessage(turn))

		// 创建 MessageFuture，用于以回调/流式方式获取 Agent 本轮产生的完整消息。
		// 返回两个值：opt 是传给 Agent 的选项，msgFuture 用于读取消息流
		msgFutureOpt, msgFuture := react.WithMessageFuture()

		var wg sync.WaitGroup
		wg.Add(1)
		// 在独立 goroutine 中启动 Agent 的流式调用
		go func() {
			defer wg.Done()
			sr, err := agent.Stream(ctx, eff, msgFutureOpt)
			if err != nil {
				panic(err)
			}
			sr.Close()
		}()

		// 从 MessageFuture 中逐条取出 Agent 本轮产生的消息流（推理、工具调用、工具结果、最终回答等）
		produced := make([]*schema.Message, 0, 4)
		iter := msgFuture.GetMessageStreams()
		idx := 0
		for {
			sr, ok, e := iter.Next()
			if e != nil {
				panic(e)
			}
			if !ok {
				break
			}
			// 将某条消息的流式分片合并为完整消息
			var chunks []*schema.Message
			for {
				m, er := sr.Recv()
				if errors.Is(er, io.EOF) {
					break
				}
				if er != nil {
					panic(er)
				}
				chunks = append(chunks, m)
			}
			full, er := schema.ConcatMessages(chunks)
			if er == nil && full != nil {
				printMessage(idx, full)
				produced = append(produced, full)
			}
			idx++
		}

		// 等待 Agent 流式调用结束
		wg.Wait()

		fmt.Printf("[Produced %d messages this turn]\n", len(produced))
		// 持久化本轮全部消息：历史 + 本轮新产生的消息
		_ = store.Write(ctx, sessionID, append(eff, produced...))

		// 演示 Query 功能：在会话历史中检索包含 "restaurant" 的消息
		hits, _ := store.Query(ctx, sessionID, "restaurant", 3)
		fmt.Printf("[Query 'restaurant' hits=%d]\n", len(hits))
		for i, h := range hits {
			fmt.Printf("  hit[%d] role=%s content=%s\n", i, h.Role, truncate(h.Content, 60))
		}
		fmt.Println("========== Turn End ==========")
	}

	// 执行两轮对话，验证记忆能力：第二轮可以结合第一轮的上下文理解"第一家餐厅"
	run("帮我找北京排名前2的餐厅。")
	run("第一家餐厅有什么菜？")
}

// printMessage 格式化打印一条消息。
// 参数:
//   - idx: 消息在本次会话中的序号
//   - m: 要打印的消息
func printMessage(idx int, m *schema.Message) {
	switch m.Role {
	case schema.Assistant:
		// 助手消息：可能是工具调用，也可能是文本回复
		if len(m.ToolCalls) > 0 {
			for _, tc := range m.ToolCalls {
				fmt.Printf("[Stream %d] role=%s tool_call=%s args=%s\n", idx, m.Role, tc.Function.Name, truncate(tc.Function.Arguments, 60))
			}
		} else {
			fmt.Printf("[Stream %d] role=%s content=%s\n", idx, m.Role, truncate(m.Content, 80))
		}
	case schema.Tool:
		// 工具结果消息
		fmt.Printf("[Stream %d] role=%s tool=%s result=%s\n", idx, m.Role, m.ToolName, truncate(m.Content, 80))
	default:
		// 其他类型消息
		fmt.Printf("[Stream %d] role=%s content=%s\n", idx, m.Role, truncate(m.Content, 80))
	}
}

// verifyGobRoundTrip 验证消息的 Gob 序列化/反序列化是否能正确往返。
// 若编解码失败则 panic，用于提前发现序列化问题。
func verifyGobRoundTrip() {
	msgs := []*schema.Message{
		schema.UserMessage("a"),
		schema.AssistantMessage("b", nil),
	}
	// 编码
	b, err := memory.EncodeMessages(msgs)
	if err != nil {
		panic(err)
	}
	// 解码
	out, err := memory.DecodeMessages(b)
	if err != nil {
		panic(err)
	}
	fmt.Printf("gob_round_trip=%d\n", len(out))
}

// truncate 将字符串截断到指定字节长度并添加省略号。
// 参数:
//   - s: 原始字符串
//   - n: 最大字节数
//
// 返回值: 截断后的字符串
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// truncateRunes 按字符数（而非字节数）截断字符串，适合中文等多字节字符场景。
// 参数:
//   - s: 原始字符串
//   - n: 最大字符数
//
// 返回值: 截断后的字符串
func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}
