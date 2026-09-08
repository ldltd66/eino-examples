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
// 本文件是"后续追问（FollowUp）"示例的程序入口，演示"行程规划代理"在信息不足时
// 通过追问代理（FollowUpAgent）向用户提问，再根据回答继续规划的完整流程：
// 1. 构建 ItineraryAgent（行程规划代理），其工具列表中挂载了 FollowUpAgent 作为子代理工具；
// 2. 以一个模糊请求发起查询（如"规划 3 天纽约游"），迫使代理通过追问代理提问；
// 3. 订阅事件流并打印；遇到追问中断时，在终端读取用户的回答，
//    通过 Runner.ResumeWithParams 恢复执行（中断 ID -> FollowUpInfo 答案）；
// 4. 直到代理退出或结束，打印"Conversation Finished"并退出。
//
// 检查点机制说明：中断与恢复使用相同 CheckPointID "1"，状态保存在内存 CheckPointStore 中。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/store: 检查点存储
// - github.com/cloudwego/eino-examples/adk/common/tool: FollowUpInfo 等类型
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	"github.com/cloudwego/eino-examples/adk/common/tool"
)

func main() {
	ctx := context.Background()
	a := NewItineraryAgent() // 构建行程规划代理
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           a,
		CheckPointStore: store.NewInMemoryStore(), // 用内存存储保存检查点（中断/恢复状态）
	})

	// 以一个模糊的请求开始，迫使代理通过追问代理询问更多信息
	iter := runner.Query(ctx, "Plan a 3-day trip to New York City.", adk.WithCheckPointID("1"))

	// 循环处理：运行 -> 追问中断 -> 用户回答 -> 恢复
	for {
		var lastEvent *adk.AgentEvent
		for {
			event, ok := iter.Next()
			if !ok {
				break
			}
			if event.Err != nil {
				log.Fatal(event.Err)
			}

			prints.Event(event) // 打印代理运行事件

			lastEvent = event
		}

		if lastEvent == nil {
			log.Fatal("last event is nil")
		}

		// 代理正常退出，对话结束
		if lastEvent.Action != nil && lastEvent.Action.Exit {
			fmt.Println("\n--- Conversation Finished ---")
			return
		}

		if lastEvent.Action == nil || lastEvent.Action.Interrupted == nil {
			fmt.Println("\n--- Conversation Finished ---")
			return
		}

		// 处理追问中断：取出问题信息，读取用户回答
		interruptCtx := lastEvent.Action.Interrupted.InterruptContexts[0]
		fuInfo := interruptCtx.Info.(*tool.FollowUpInfo)

		scanner := bufio.NewScanner(os.Stdin)
		fmt.Print("\nYour answer: ")
		scanner.Scan()
		fmt.Println()
		nInput := scanner.Text()

		fuInfo.UserAnswer = nInput // 用户回答写回中断信息

		// 恢复执行：把回答交给追问工具对应的中断点
		var err error
		iter, err = runner.ResumeWithParams(ctx, "1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptCtx.ID: fuInfo,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}
}
