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
// 本文件是"人工审批（Approval）"示例的程序入口：
// 1. 可选接入 Coze Loop 可观测性（需要 COZELOOP_API_TOKEN 与 COZELOOP_WORKSPACE_ID 环境变量）；
// 2. 构建票务预订代理并配置检查点存储，用固定检查点 ID 运行查询；
// 3. 代理调用 BookTicket 工具前触发审批中断，程序从事件中取出 interruptID；
// 4. 在终端提示用户输入 Y/N（拒绝时还需填写原因），构造 ApprovalResult；
// 5. 通过 Runner.ResumeWithParams 把审批结果与该中断 ID 关联后恢复执行。
//
// 检查点机制说明：
// 这里"查询-中断-恢复"发生在同一进程；生产环境中，查询与恢复可以在不同进程/机器上，
// 只要使用相同的 CheckPointID，并在创建 Runner 时提供了分布式 CheckPointStore 即可。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/callbacks/cozeloop: Coze Loop 可观测性回调
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/callbacks: 回调机制
// - github.com/coze-dev/cozeloop-go: Coze Loop Go SDK
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/store: 检查点存储
// - github.com/cloudwego/eino-examples/adk/common/tool: 审批结果类型
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/callbacks"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	"github.com/cloudwego/eino-examples/adk/common/tool"
)

func main() {
	ctx := context.Background()

	// 读取 Coze Loop 可观测性配置（可选）
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID") // 使用 Coze Loop 追踪；接入方式见 https://loop.coze.cn/open/docs/cozeloop/go-sdk#4a8c980e

	var handlers []callbacks.Handler
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		// 配置并启动 Coze Loop 客户端，注册全局回调 handler
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			panic(err)
		}
		defer func() {
			// 等待 5 秒确保追踪数据上报后关闭客户端
			time.Sleep(5 * time.Second)
			client.Close(ctx)
		}()
		handlers = append(handlers, clc.NewLoopHandler(client))
	}
	callbacks.AppendGlobalHandlers(handlers...)

	// 构建票务预订代理
	a := NewTicketBookingAgent()
	runner := adk.NewRunner(context.Background(), adk.RunnerConfig{
		EnableStreaming: true, // 可在此关闭流式输出
		Agent:           a,

		// 提供 CheckPointStore，让 eino 持久化代理执行状态以便后续恢复。
		// 这里使用内存存储以保证简单；真实场景可用 Redis 等分布式存储持久化检查点。
		CheckPointStore: store.NewInMemoryStore(),
	})
	// 以固定检查点 ID "1" 运行查询
	iter := runner.Query(context.Background(), "book a ticket for Martin, to Beijing, on 2025-12-01, the phone number is 1234567. directly call tool.", adk.WithCheckPointID("1"))

	// 消费事件，记录最后一个事件（用于判断是否发生审批中断）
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

	// 校验最后一个事件是中断事件
	if lastEvent == nil {
		log.Fatal("last event is nil")
	}
	if lastEvent.Action == nil || lastEvent.Action.Interrupted == nil {
		log.Fatal("last event is not an interrupt event")
	}

	// interruptID 是 Eino 定位"中断发生在哪"的关键标识，
	// 后续恢复时必须把同一个 interruptID 与审批结果一起交还给 Eino。
	interruptID := lastEvent.Action.Interrupted.InterruptContexts[0].ID

	// 在终端等待用户输入审批决定（Y/N）
	var apResult *tool.ApprovalResult
	for {
		scanner := bufio.NewScanner(os.Stdin)
		fmt.Print("your input here: ")
		scanner.Scan()
		fmt.Println()
		nInput := scanner.Text()
		if strings.ToUpper(nInput) == "Y" {
			apResult = &tool.ApprovalResult{Approved: true} // 批准
			break
		} else if strings.ToUpper(nInput) == "N" {
			// 拒绝时需要填写原因
			fmt.Print("Please provide a reason for denial: ")
			scanner.Scan()
			reason := scanner.Text()
			fmt.Println()
			apResult = &tool.ApprovalResult{Approved: false, DisapproveReason: &reason}
			break
		}

		fmt.Println("invalid input, please input Y or N")
	}

	// 这里直接在原 Runner.Query 所在实例上恢复执行。
	// 真实场景中，最初的 Runner.Run/Query 与后续的 Runner.ResumeWithParams
	// 可以发生在不同进程或机器上，只要使用相同的 CheckPointID，
	// 且创建 Runner 时提供了分布式 CheckPointStore 即可。
	iter, err := runner.ResumeWithParams(context.Background(), "1", &adk.ResumeParams{
		Targets: map[string]any{
			interruptID: apResult, // 把审批结果关联到中断 ID
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}

		if event.Err != nil {
			log.Fatal(event.Err)
		}

		prints.Event(event)
	}
}
