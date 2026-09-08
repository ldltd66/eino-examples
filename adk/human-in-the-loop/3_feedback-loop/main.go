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
// 本文件是"反馈循环（Feedback Loop）"示例的程序入口，演示写作代理 + 人工审查代理的循环协作：
// 1. 构建 WriterAgent（内部含写诗子代理与 ReviewAgent 审查子代理组成的 LoopAgent）；
// 2. 运行查询让代理写一首关于土豆的短诗；
// 3. 作品写完后进入 ReviewAgent 的审查中断，等待用户提供反馈；
// 4. 用户输入反馈文本（或 "NO NEED TO EDIT" 表示无需修改）后，
//    通过 Runner.ResumeWithParams 把反馈交给审查代理，审查代理把反馈作为消息交给写诗代理，
//    写诗代理据此修改，再次进入审查……如此循环直到用户满意。
//
// 检查点机制说明：中断与恢复使用相同的 CheckPointID "1"，并通过内存 CheckPointStore 保存状态。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/schema: 消息/类型注册
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/store: 检查点存储
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
)

// 初始化函数：使用带名称的方式注册中断信息类型，确保检查点持久化时能够正确反序列化。
func init() {
	// 注册指针类型，因为中断上下文中保存的是 *FeedbackInfo
	schema.RegisterName[*FeedbackInfo]("human_in_the_loop.FeedbackInfo")
}

func main() {
	// 创建背景上下文，构建写作代理（LoopAgent：写诗子代理 + 审查子代理）
	ctx := context.Background()
	a := NewWriterAgent()
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true, // 可在此关闭流式输出
		Agent:           a,
		CheckPointStore: store.NewInMemoryStore(),
	})
	// 运行查询（写一首 20 词以内的土豆短诗）
	iter := runner.Query(ctx, "write a short poem about potato, in under 20 words", adk.WithCheckPointID("1"))

	// 循环处理"运行 -> 审查中断 -> 恢复"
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

			prints.Event(event)

			lastEvent = event
		}

		if lastEvent == nil {
			log.Fatal("last event is nil")
		}

		// 对话正常结束（审查通过，无需再改）
		if lastEvent.Action != nil && lastEvent.Action.Exit {
			return
		}

		if lastEvent.Action == nil || lastEvent.Action.Interrupted == nil {
			log.Fatal("last event is not an interrupt event")
		}

		// 取出审查中断信息（含原始内容）与中断 ID
		reInfo := lastEvent.Action.Interrupted.InterruptContexts[0].Info.(*FeedbackInfo)
		interruptID := lastEvent.Action.Interrupted.InterruptContexts[0].ID

		// 在终端读取用户反馈
		for {
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("your input here: ")
			scanner.Scan()
			fmt.Println()
			nInput := scanner.Text()
			if strings.ToUpper(nInput) == "NO NEED TO EDIT" {
				reInfo.NoNeedToEdit = true // 内容无需修改
				break
			} else {
				reInfo.Feedback = &nInput // 提供修改反馈
				break
			}
		}

		var err error
		// 恢复执行：把反馈与该中断 ID 关联后交还给代理
		iter, err = runner.ResumeWithParams(ctx, "1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: reInfo,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}
}
