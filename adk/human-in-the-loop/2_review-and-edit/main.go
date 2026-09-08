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
// 本文件是"审查并编辑（Review-and-Edit）"示例的程序入口：
// 1. 构建票务代理并用固定检查点 ID 运行查询；
// 2. 代理调用 BookTicket 前触发审查-编辑中断，从事件中取出初始工具参数（Info）；
// 3. 在终端读取用户的三种选择并构造 ReviewEditResult：
//    - 输入修改后的参数 JSON：表示用新参数执行工具；
//    - 输入 "no need to edit"：表示参数无需修改，直接执行；
//    - 输入 "n"：表示不批准（可选填写原因）并拒绝执行；
// 4. 把结果写回 ReviewEditInfo 并通过 Runner.ResumeWithParams 恢复执行；
// 5. 循环直到对话正常结束（Action.Exit）。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/store: 检查点存储
// - github.com/cloudwego/eino-examples/adk/common/tool: 审查-编辑结果类型
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	"github.com/cloudwego/eino-examples/adk/common/tool"
)

func main() {
	ctx := context.Background()
	a := NewTicketAgent()
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           a,
		CheckPointStore: store.NewInMemoryStore(),
	})

	// 以固定检查点 ID 运行查询
	iter := runner.Query(ctx, "book a ticket for Martin, to Beijing, on 2025-12-01, the phone number is 1234567. directly call tool.", adk.WithCheckPointID("1"))

	// 循环处理"运行 -> 中断 -> 恢复"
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

		// 对话正常结束
		if lastEvent.Action != nil && lastEvent.Action.Exit {
			fmt.Println("\n--- Conversation Finished ---")
			return
		}

		// 非中断结束（异常/提前结束）
		if lastEvent.Action == nil || lastEvent.Action.Interrupted == nil {
			fmt.Println("\n--- Conversation Finished ---")
			return
		}

		// 处理审查-编辑中断：取出中断上下文与初始工具参数
		interruptCtx := lastEvent.Action.Interrupted.InterruptContexts[0]
		reInfo := interruptCtx.Info.(*tool.ReviewEditInfo)

		// 在终端读取用户的审查结果
		scanner := bufio.NewScanner(os.Stdin)
		fmt.Print("\nYour input: ")
		scanner.Scan()
		fmt.Println()
		nInput := scanner.Text()

		result := &tool.ReviewEditResult{}
		switch strings.ToLower(nInput) {
		case "no need to edit":
			result.NoNeedToEdit = true // 无需修改，直接执行工具
		case "n":
			result.Disapproved = true // 拒绝执行
			fmt.Print("Reason for disapproval (optional): ")
			scanner.Scan()
			reason := scanner.Text()
			if reason != "" {
				result.DisapproveReason = &reason
			}
		default:
			result.EditedArgumentsInJSON = &nInput // 提供修改后的参数 JSON
		}
		reInfo.ReviewResult = result // 把审查结果写回中断信息

		var err error
		// 恢复执行：把审查结果与该中断 ID 关联
		iter, err = runner.ResumeWithParams(ctx, "1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptCtx.ID: reInfo,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}
}
