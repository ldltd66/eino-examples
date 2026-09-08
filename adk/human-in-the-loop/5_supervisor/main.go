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
// 本文件是"监督者 + 人工审批"示例的程序入口，演示在一个金融监督者系统中
// 对敏感操作（资金转账）进行人类审批的完整流程：
// 1. 构建财务主管监督者（buildFinancialSupervisor）；
// 2. 以"查询余额并转账 $500"发起查询：主管先把任务派给账户代理查询余额，
//    再把转账任务派给交易代理；
// 3. 交易代理调用被包装为 InvokableApprovableTool 的 transfer_funds 工具时，
//    会触发人工审批中断；main 循环里打印 "APPROVAL REQUIRED"，在终端读取 Y/N；
//    - 选 Y：批准（ApprovalResult{Approved:true}）；
//    - 选 N：拒绝并输入原因（ApprovalResult{Approved:false, DisapproveReason}）；
// 4. 通过 Runner.ResumeWithParams 把审批结果交还给对应中断点，继续执行直到结束。
//
// 检查点机制说明：过程使用 CheckPointID "supervisor-1"，状态保存在内存 CheckPointStore。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/{prints,store,tool}: 事件打印、检查点存储、审批结果类型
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

	// 构建财务主管监督者（主管 + 账户代理 + 交易代理）
	sv, err := buildFinancialSupervisor(ctx)
	if err != nil {
		log.Fatalf("build financial supervisor failed: %v", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           sv,
		CheckPointStore: store.NewInMemoryStore(), // 内存检查点存储
	})

	// 任务：先查余额，再由交易代理转账，转账需要人工审批
	query := "Check my checking account balance, and then transfer $500 from checking to savings account."
	fmt.Println("\n========================================")
	fmt.Println("User Query:", query)
	fmt.Println("========================================")
	fmt.Println()

	iter := runner.Query(ctx, query, adk.WithCheckPointID("supervisor-1"))

	// 循环处理：运行 -> 审批中断 -> 用户 Y/N -> 恢复
	for {
		// 消费事件直到当前阶段结束；若发生中断则返回中断事件
		lastEvent, interrupted := processEvents(iter)
		if !interrupted {
			break // 无中断，执行完成
		}

		interruptCtx := lastEvent.Action.Interrupted.InterruptContexts[0]
		interruptID := interruptCtx.ID

		fmt.Println("\n========================================")
		fmt.Println("APPROVAL REQUIRED")
		fmt.Println("========================================")

		// 读取用户的审批决定
		var apResult *tool.ApprovalResult
		for {
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("Approve this transaction? (Y/N): ")
			scanner.Scan()
			fmt.Println()
			nInput := scanner.Text()
			if strings.ToUpper(nInput) == "Y" {
				apResult = &tool.ApprovalResult{Approved: true} // 批准
				break
			} else if strings.ToUpper(nInput) == "N" {
				// 拒绝：要求输入原因
				fmt.Print("Please provide a reason for denial: ")
				scanner.Scan()
				reason := scanner.Text()
				fmt.Println()
				apResult = &tool.ApprovalResult{Approved: false, DisapproveReason: &reason}
				break
			}
			fmt.Println("Invalid input, please enter Y or N")
		}

		fmt.Println("\n========================================")
		fmt.Println("Resuming execution...")
		fmt.Println("========================================")
		fmt.Println()

		// 恢复执行：把审批结果交给对应中断点
		iter, err = runner.ResumeWithParams(ctx, "supervisor-1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: apResult,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}

	fmt.Println("\n========================================")
	fmt.Println("Execution completed")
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
		return lastEvent, true // 发生了中断，等待用户审批
	}
	return lastEvent, false
}
