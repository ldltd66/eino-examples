/*
 * Copyright 2026 CloudWeGo Authors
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
// 本文件是"Agentic Research Assistant"示例的程序入口：
// 1. prepareWorkspace：在示例源码目录下创建 workspace 工作目录，并确定报告路径；
// 2. 清空上一轮遗留的 research_report.md（若存在）；
// 3. newResearchAssistant：构建研究代理；
// 4. 通过 TypedRunner 运行一组 AgenticMessage（用户请求），流式打印每一轮消息；
// 5. validateResearchReport：校验报告确实生成且非空。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（TypedRunner、TypedGetMessage）
// - github.com/cloudwego/eino/schema: 消息结构（AgenticMessage）
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// main 函数是程序入口点，驱动研究助手完成一次完整的研究报告生成。
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 准备工作目录（在示例源码旁创建 workspace 目录）
	workspaceDir, err := prepareWorkspace()
	if err != nil {
		log.Fatal(err)
	}

	// 确定报告路径，并删除上一次运行遗留的报告文件（不存在时忽略）
	reportPath := filepath.Join(workspaceDir, "research_report.md")
	if err := os.Remove(reportPath); err != nil && !os.IsNotExist(err) {
		log.Fatal(fmt.Errorf("remove previous research report: %w", err))
	}

	// 构建研究代理
	agent, err := newResearchAssistant(ctx, reportPath)
	if err != nil {
		log.Fatal(err)
	}

	// 创建类型化 Runner 并开启流式输出
	runner := adk.NewTypedRunner[*schema.AgenticMessage](adk.TypedRunnerConfig[*schema.AgenticMessage]{
		Agent:           agent,
		EnableStreaming: true,
	})

	// 构造用户请求消息
	input := schema.UserAgenticMessage(userRequest(reportPath))

	// 打印运行信息
	fmt.Println("Running Agentic Research Assistant...")
	fmt.Printf("provider: %s\n", selectedAgenticProvider())
	fmt.Printf("workspace: %s\n", workspaceDir)
	printAgenticMessage(1, input)

	// 运行代理，传入 AgenticModel 的运行参数（服务端工具、思考/推理等）
	iter := runner.Run(ctx, []*schema.AgenticMessage{input},
		adk.WithChatModelOptions(agenticRunOptions()),
	)

	// 流式消费事件并打印每一条 AgenticMessage
	messageIndex := 1
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Fatal(event.Err)
		}

		// 从事件中提取消息对象
		msg, _, err := adk.TypedGetMessage(event)
		if err != nil {
			log.Fatal(err)
		}
		if msg != nil {
			messageIndex++
			printAgenticMessage(messageIndex, msg)
		}
	}

	// 校验研究报告已生成且非空
	if err := validateResearchReport(reportPath); err != nil {
		log.Fatal(err)
	}

	fmt.Printf("\nDone. Research report: %s\n", reportPath)
}

// printAgenticMessage 以带编号的格式打印一条 AgenticMessage。
//
// 参数：
//   - index: 消息序号
//   - msg: 待打印的消息，nil 时直接返回
func printAgenticMessage(index int, msg *schema.AgenticMessage) {
	if msg == nil {
		return
	}
	fmt.Printf("\n--- AgenticMessage #%d ---\n", index)
	fmt.Print(msg.String())
}

// prepareWorkspace 解析当前源码文件所在目录，并在其下创建 workspace 子目录。
//
// 返回值：
//   - string: workspace 目录的绝对路径
//   - error: 解析源码路径或创建目录失败时的错误
func prepareWorkspace() (string, error) {
	// runtime.Caller(0) 获取当前源码文件路径
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve current source file")
	}

	workspaceDir := filepath.Join(filepath.Dir(file), "workspace")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		return "", fmt.Errorf("create workspace: %w", err)
	}
	return workspaceDir, nil
}

// validateResearchReport 校验研究报告文件已经生成且内容非空。
//
// 参数：
//   - reportPath: 报告文件路径
//
// 返回值：
//   - error: 文件不存在或内容为空时返回错误
func validateResearchReport(reportPath string) error {
	content, err := os.ReadFile(reportPath)
	if err != nil {
		return fmt.Errorf("research report was not generated: %w", err)
	}
	if strings.TrimSpace(string(content)) == "" {
		return fmt.Errorf("research report is empty: %s", reportPath)
	}
	return nil
}
