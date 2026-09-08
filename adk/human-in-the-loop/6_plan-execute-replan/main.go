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
// 本文件是"规划-执行-重规划 + 人工审批"示例的程序入口，演示旅行规划代理
// 在预订航班 / 酒店时需要用户审查确认的完整流程：
// 1. 构建 travel planning agent（规划者 + 执行者 + 重规划者）并启动查询
//    （规划 2025-10-15 从纽约出发的 3 天东京行程，需订机票酒店并推荐景点）；
// 2. 循环消费事件；执行者调用 book_flight / book_hotel（被包装为
//    InvokableReviewEditTool）时触发审查中断，main 循环打印 "REVIEW REQUIRED"
//    并展示工具名与参数，然后在终端读取用户的决定：
//    - 'ok'/'yes'/'y'：原样批准（NoNeedToEdit=true）；
//    - 'n'/'no'：拒绝并可附原因（Disapproved=true）；
//    - 其他输入：当作修改后的 JSON 参数提交（EditedArgumentsInJSON）；
// 3. 通过 Runner.ResumeWithParams 把审查结果交还对应中断点，继续执行直至完成。
//
// 检查点机制说明：过程使用 CheckPointID "travel-plan-1"，保存在内存 CheckPointStore；
// 若无限速设置（RATE_LIMIT_DELAY_MS）可在 .env 或在命令行设置。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/{prints,store,tool}: 事件打印、检查点存储、审查结果类型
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

	// 构建旅行规划代理
	agent, err := NewTravelPlanningAgent(ctx)
	if err != nil {
		log.Fatalf("failed to create travel planning agent: %v", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
		CheckPointStore: store.NewInMemoryStore(), // 内存检查点存储
	})

	// 用户请求：从纽约出发的东京 3 日游，需订航班、酒店并推荐景点
	query := `Plan a 3-day trip to Tokyo starting from New York on 2025-10-15. 
I need to book flights and a hotel. Also recommend some must-see attractions.
Today is 2025-09-01.`

	fmt.Println("\n========================================")
	fmt.Println("User Query:", query)
	fmt.Println("========================================")
	fmt.Println()

	iter := runner.Query(ctx, query, adk.WithCheckPointID("travel-plan-1"))

	// 循环处理：运行 -> 审查中断 -> 用户决定 -> 恢复
	for {
		// 消费事件直到当前阶段结束；若发生中断则返回中断事件
		lastEvent, interrupted := processEvents(iter)
		if !interrupted {
			break // 无中断，执行完成
		}

		interruptCtx := lastEvent.Action.Interrupted.InterruptContexts[0]
		interruptID := interruptCtx.ID
		reInfo := interruptCtx.Info.(*tool.ReviewEditInfo) // 审查中断信息：含工具名与参数

		fmt.Println("\n========================================")
		fmt.Println("REVIEW REQUIRED")
		fmt.Println("========================================")
		fmt.Printf("Tool: %s\n", reInfo.ToolName)
		fmt.Printf("Arguments: %s\n", reInfo.ArgumentsInJSON)
		fmt.Println("----------------------------------------")
		fmt.Println("Options:")
		fmt.Println("  - Type 'ok' to approve as-is")
		fmt.Println("  - Type 'n' to reject")
		fmt.Println("  - Or enter modified JSON arguments")
		fmt.Println("----------------------------------------")

		// 读取用户的审查决定
		scanner := bufio.NewScanner(os.Stdin)
		fmt.Print("Your choice: ")
		scanner.Scan()
		nInput := scanner.Text()
		fmt.Println()

		result := &tool.ReviewEditResult{}
		switch strings.ToLower(strings.TrimSpace(nInput)) {
		case "ok", "yes", "y":
			result.NoNeedToEdit = true // 原样批准
		case "n", "no":
			// 拒绝：可选填写原因
			result.Disapproved = true
			fmt.Print("Reason for rejection (optional): ")
			scanner.Scan()
			reason := scanner.Text()
			if reason != "" {
				result.DisapproveReason = &reason
			}
		default:
			result.EditedArgumentsInJSON = &nInput // 用户直接给修改后的 JSON 参数
		}

		reInfo.ReviewResult = result

		fmt.Println("\n========================================")
		fmt.Println("Resuming execution...")
		fmt.Println("========================================")
		fmt.Println()

		// 恢复执行：把审查结果交给对应中断点
		iter, err = runner.ResumeWithParams(ctx, "travel-plan-1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: reInfo,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}

	fmt.Println("\n========================================")
	fmt.Println("Travel planning completed!")
	fmt.Println("========================================")
}

// processEvents 消费迭代器中的全部事件并打印，直到流结束。
//
// 参数：
//   - iter: 代理事件迭代器
//
// 返回值：
//   - *adk.AgentEvent: 最后一个事件（可能为 nil）
//   - bool: 若最后一个事件是中断事件（Action.Interrupted 不为 nil）则返回 true
func processEvents(iter *adk.AsyncIterator[*adk.AgentEvent]) (*adk.AgentEvent, bool) {
	var lastEvent *adk.AgentEvent
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatal(event.Err)
		}

		prints.Event(event) // 打印事件
		lastEvent = event
	}

	if lastEvent == nil {
		return nil, false
	}
	if lastEvent.Action != nil && lastEvent.Action.Interrupted != nil {
		return lastEvent, true // 发生了中断，等待用户审查
	}
	return lastEvent, false
}
