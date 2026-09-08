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
// 本文件是"监督者 + 规划-执行-重规划 + 人工审批"示例的程序入口，演示项目管理
// 监督者在启用项目执行子代理（planexecute）时，对预算法配进行人工审批的完整流程：
// 1. 构建项目管理监督者（主管 + 研究子代理 + 项目执行子代理）；
// 2. 以"设立 Customer Portal 项目（需求分析、设计、$150,000 预算、安排团队）"发起查询；
//    主管把任务分派给项目执行子代理，后者制定计划并逐步执行；
// 3. 执行到 allocate_budget（被包装为 InvokableApprovableTool）时触发审批中断，
//    main 循环打印 "APPROVAL REQUIRED"，在终端读取 Y/N（拒绝需填写原因）；
// 4. 通过 Runner.ResumeWithParams 把审批结果交还对应中断点，继续执行直到完成。
//
// 检查点机制说明：过程使用 CheckPointID "project-setup-1"，状态保存在内存 CheckPointStore。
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

	// 构建项目管理监督者
	sv, err := buildProjectManagerSupervisor(ctx)
	if err != nil {
		log.Fatalf("build project manager supervisor failed: %v", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           sv,
		CheckPointStore: store.NewInMemoryStore(), // 内存检查点存储
	})

	// 任务：新设 Customer Portal 项目，含需求分析、设计、工程部门拨 $150,000 预算、安排团队
	query := `Set up a new project called "Customer Portal" for the engineering department. 
This should include analyzing requirements, creating a design, allocating a budget of $150,000 from engineering, 
and assigning a team of Alice, Bob, and Charlie starting from 2025-02-01.`

	fmt.Println("\n========================================")
	fmt.Println("User Query:", query)
	fmt.Println("========================================")
	fmt.Println()

	iter := runner.Query(ctx, query, adk.WithCheckPointID("project-setup-1"))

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
			fmt.Print("Approve this budget allocation? (Y/N): ")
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
		iter, err = runner.ResumeWithParams(ctx, "project-setup-1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: apResult,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}

	fmt.Println("\n========================================")
	fmt.Println("Project setup completed!")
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
