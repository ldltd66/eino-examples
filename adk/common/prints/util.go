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
// 本文件提供了 eino ADK 示例项目通用的代理事件打印工具。
// 通过 Event 函数可以将代理产生的各类事件以易读的文本格式输出到终端，
// 方便开发者在示例运行过程中观察代理的执行过程和结果。
//
// 支持的事件类型：
// 1. 完整消息：打印回答内容（answer）或工具响应（tool response）
// 2. 流式消息：实时打印消息内容块，并自动换行优化显示
// 3. 工具调用：打印工具名称和参数（对流式工具调用会按索引合并后打印）
// 4. 代理动作：打印转移（transfer）、中断（interrupted）、退出（exit）动作
// 5. 错误信息：打印事件中的错误
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/schema: 消息定义
// - github.com/cloudwego/eino-examples/internal/logs: 日志工具

package prints

import (
	"fmt"
	"io"
	"log"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/internal/logs"
)

// Event 打印一个代理事件（AgentEvent）的信息到终端。
//
// 功能说明：
// 将代理事件的各个组成部分以分行文本格式输出：
// 1. 先打印代理名称（name）和运行路径（path）
// 2. 处理消息输出：完整消息直接打印，流式消息分块打印并合并工具调用
// 3. 处理代理动作：转移、中断、退出
// 4. 处理错误信息
//
// 流式消息的断行逻辑：
// - 当一行字符数达到 maxCharNumOfOneRow（120）时自动换行
// - 遇到换行符时重置行字符计数
//
// 参数：
//   - event: 代理产生的事件
//
// 返回值：无
func Event(event *adk.AgentEvent) {
	// 打印代理名称和运行路径
	fmt.Printf("name: %s\npath: %s", event.AgentName, event.RunPath)

	// 处理消息输出部分
	if event.Output != nil && event.Output.MessageOutput != nil {
		// 处理完整（非流式）消息
		if m := event.Output.MessageOutput.Message; m != nil {
			// 如果消息有内容，根据角色区分打印形式
			if len(m.Content) > 0 {
				if m.Role == schema.Tool {
					fmt.Printf("\ntool response: %s", m.Content) // 工具结果消息
				} else {
					fmt.Printf("\nanswer: %s", m.Content) // 普通回答消息
				}
			}
			// 如果消息包含工具调用，逐一打印工具名称和参数
			if len(m.ToolCalls) > 0 {
				for _, tc := range m.ToolCalls {
					fmt.Printf("\ntool name: %s", tc.Function.Name)
					fmt.Printf("\narguments: %s", tc.Function.Arguments)
				}
			}
		} else if s := event.Output.MessageOutput.MessageStream; s != nil {
			// 处理流式消息输出（按块接收）
			// toolMap 用于按工具调用索引分组缓存流式块
			toolMap := map[int][]*schema.Message{}
			var contentStart bool     // 标记是否已经开始输出内容
			charNumOfOneRow := 0      // 当前行字符数
			maxCharNumOfOneRow := 120 // 每行最大字符数
			for {
				// 逐块接收流式消息
				chunk, err := s.Recv()
				if err != nil {
					if err == io.EOF { // 流结束
						break
					}
					fmt.Printf("error: %v", err)
					return
				}

				// 处理文本内容块
				if chunk.Content != "" {
					// 首次输出内容时打印前缀标签
					if !contentStart {
						contentStart = true
						if chunk.Role == schema.Tool {
							fmt.Printf("\ntool response: ")
						} else {
							fmt.Printf("\nanswer: ")
						}
					}

					// 统计当前行字符数，超出阈值时自动换行
					charNumOfOneRow += len(chunk.Content)
					if strings.Contains(chunk.Content, "\n") {
						// 内容包含换行符时重置行计数
						charNumOfOneRow = 0
					} else if charNumOfOneRow >= maxCharNumOfOneRow {
						// 超过单行最大字符数，换行
						fmt.Printf("\n")
						charNumOfOneRow = 0
					}
					fmt.Printf("%v", chunk.Content)
				}

				// 处理工具调用块，按索引缓存，等待后续合并
				if len(chunk.ToolCalls) > 0 {
					for _, tc := range chunk.ToolCalls {
						index := tc.Index
						if index == nil {
							// 流式工具调用必须带索引，否则无法正确合并
							logs.Fatalf("index is nil")
						}
						// 将工具调用块按索引追加到分组
						toolMap[*index] = append(toolMap[*index], &schema.Message{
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

			// 流结束后，合并各索引分组的工具调用并打印
			for _, msgs := range toolMap {
				// 将同一索引下的多个消息片段合并成完整的工具调用
				m, err := schema.ConcatMessages(msgs)
				if err != nil {
					log.Fatalf("ConcatMessage failed: %v", err)
					return
				}
				fmt.Printf("\ntool name: %s", m.ToolCalls[0].Function.Name)
				fmt.Printf("\narguments: %s", m.ToolCalls[0].Function.Arguments)
			}
		}
	}

	// 处理代理动作事件
	if event.Action != nil {
		// 代理转移动作
		if event.Action.TransferToAgent != nil {
			fmt.Printf("\naction: transfer to %v", event.Action.TransferToAgent.DestAgentName)
		}
		// 中断动作
		if event.Action.Interrupted != nil {
			for _, ic := range event.Action.Interrupted.InterruptContexts {
				// 如果中断信息实现 Stringer 接口，使用其 String() 方法
				str, ok := ic.Info.(fmt.Stringer)
				if ok {
					fmt.Printf("\n%s", str.String())
				} else {
					fmt.Printf("\n%v", ic.Info)
				}
			}
		}
		// 退出动作
		if event.Action.Exit {
			fmt.Printf("\naction: exit")
		}
	}

	// 处理错误信息
	if event.Err != nil {
		fmt.Printf("\nerror: %v", event.Err)
	}

	// 打印两个空行，分隔不同事件
	fmt.Println()
	fmt.Println()
}
