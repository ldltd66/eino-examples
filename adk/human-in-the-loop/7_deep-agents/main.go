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
// 本文件是"深度代理 + 人工澄清"示例的程序入口，演示数据分析深度代理在
// 分析前向用户提出澄清问题、用户逐题回答后继续执行的完整流程：
// 1. 构建 DataAnalysisDeepAgent（先澄清，再调度研究/分析子代理）；
// 2. 以"分析市场趋势并提供投资建议"发起查询；
// 3. 主代理先调用 FollowUpTool 触发澄清中断，main 循环打印 "CLARIFICATION NEEDED"
//    并按序列出问题，用户在终端逐题回答，答案以换行拼接写入 FollowUpInfo.UserAnswer；
// 4. 通过 Runner.ResumeWithParams 把答案交还对应中断点，代理据此继续研究并给出结论。
//
// 检查点机制说明：过程使用 CheckPointID "deep-analysis-1"，状态保存在内存 CheckPointStore。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino-examples/adk/common/{prints,store,tool}: 事件打印、检查点存储、FollowUp 类型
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

	// 构建数据分析深度代理
	agent, err := NewDataAnalysisDeepAgent(ctx, newRateLimitedModel())
	if err != nil {
		log.Fatalf("failed to create deep agent: %v", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
		CheckPointStore: store.NewInMemoryStore(), // 内存检查点存储
	})

	query := "Analyze the market trends and provide investment recommendations."

	fmt.Println("\n========================================")
	fmt.Println("User Query:", query)
	fmt.Println("========================================")
	fmt.Println()

	iter := runner.Query(ctx, query, adk.WithCheckPointID("deep-analysis-1"))

	// 循环处理：运行 -> 澄清中断 -> 用户回答 -> 恢复
	for {
		// 消费事件直到当前阶段结束；若发生中断则返回中断事件
		lastEvent, interrupted := processEvents(iter)
		if !interrupted {
			break // 无中断，执行完成
		}

		interruptCtx := lastEvent.Action.Interrupted.InterruptContexts[0]
		interruptID := interruptCtx.ID
		followUpInfo := interruptCtx.Info.(*tool.FollowUpInfo) // 澄清问题信息

		fmt.Println("\n========================================")
		fmt.Println("CLARIFICATION NEEDED")
		fmt.Println("========================================")
		fmt.Println("The agent needs more information to proceed:")
		fmt.Println()
		// 展示代理提出的澄清问题
		for i, q := range followUpInfo.Questions {
			fmt.Printf("  %d. %s\n", i+1, q)
		}
		fmt.Println()
		fmt.Println("----------------------------------------")

		// 逐题读取用户的回答
		scanner := bufio.NewScanner(os.Stdin)
		var answers []string
		for i, q := range followUpInfo.Questions {
			fmt.Printf("Answer for Q%d (%s): ", i+1, truncate(q, 50))
			scanner.Scan()
			answers = append(answers, scanner.Text())
		}

		followUpInfo.UserAnswer = strings.Join(answers, "\n") // 回答拼接入中断信息

		fmt.Println("\n========================================")
		fmt.Println("Resuming with your answers...")
		fmt.Println("========================================")
		fmt.Println()

		// 恢复执行：把回答交给对应中断点
		iter, err = runner.ResumeWithParams(ctx, "deep-analysis-1", &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: followUpInfo,
			},
		})
		if err != nil {
			log.Fatal(err)
		}
	}

	fmt.Println("\n========================================")
	fmt.Println("Analysis completed!")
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
		return lastEvent, true // 发生了中断，等待用户澄清
	}
	return lastEvent, false
}

// truncate 将超长字符串截断到 maxLen 长度，超出部分以 "..." 结尾。
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
