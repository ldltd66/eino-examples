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

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino-examples/internal/logs"
	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses"
)

// newAgenticModelCallback 创建并返回一个 agenticModelCallback 实例。
// 返回值: 用于打印 Agentic 模型完整输出的回调处理器
func newAgenticModelCallback() *agenticModelCallback {
	return &agenticModelCallback{}
}

// agenticModelCallback 实现 Agentic 模型回调，在模型每次完整输出结束时被触发，
// 用于把模型的推理过程、工具调用、服务端工具结果与最终文本实时打印到终端。
type agenticModelCallback struct{}

// OnEndWithStreamOutput 处理 Agentic 模型流式输出结束的回调。
// 它会启动一个 goroutine 异步消费 output 流，并按 ContentBlock 类型分类着色打印，
// 具体类型包括：
//   - 推理内容（reasoning，黄色）
//   - 函数工具调用（function tool call，紫色）
//   - 服务端工具调用与结果（server tool call / result，紫色/绿色）
//   - 助手最终文本（assistant generated text，青色）
//
// 参数:
//   - ctx: 上下文
//   - runInfo: 本次模型运行的元信息（如节点名称）
//   - output: 流式输出读取器
//
// 返回值: 原样返回的上下文
func (a *agenticModelCallback) OnEndWithStreamOutput(ctx context.Context, runInfo *callbacks.RunInfo, output *schema.StreamReader[*model.AgenticCallbackOutput]) context.Context {
	// 打印该次模型运行所属节点的名称
	printHeader(fmt.Sprintf("AgenticModel Name: %s", runInfo.Name), "\033[36m")

	go func() {
		var (
			lastBlockType schema.ContentBlockType // 上一次打印的块类型，用于在类型切换时打印区块标题
			lineLength    int                     // 当前行累计显示宽度（中文按 2 计），用于自动换行
		)

		// 逐个消费流式输出分片
		for {
			chunk, err := output.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break // 输出流读完
				}
				logs.Errorf("read streaming output failed, err: %v", err)
				return
			}

			// 忽略无消息体的分片
			if chunk.Message == nil {
				continue
			}

			// 按 ContentBlock 类型分类打印
			for _, block := range chunk.Message.ContentBlocks {
				switch block.Type {
				case schema.ContentBlockTypeReasoning:
					// 块类型切换时打印"reasoning"标题
					if lastBlockType != block.Type {
						printHeader("reasoning", "\033[33m")
						lineLength = 0
					}

					// 逐行输出并处理自动换行
					lineLength = printWrapped(block.Reasoning.Text, lineLength)

					lastBlockType = block.Type

				case schema.ContentBlockTypeFunctionToolCall:
					// 本地函数工具调用：打印工具名与参数
					if lastBlockType != block.Type {
						printHeader(fmt.Sprintf("call function tool: %s", block.FunctionToolCall.Name), "\033[35m")
						lineLength = 0
					}

					lineLength = printWrapped(block.FunctionToolCall.Arguments, lineLength)

					lastBlockType = block.Type

				case schema.ContentBlockTypeServerToolCall:
					// 服务端工具调用（如 web_search）：打印工具名与执行状态
					if lastBlockType != block.Type {
						printHeader(fmt.Sprintf("call server tool: %s", block.ServerToolCall.Name), "\033[35m")
						lineLength = 0
					}

					// 若服务端工具尚未完成，则打印当前状态（如 in_progress...）
					status, ok := agenticark.GetItemStatus(block)
					if ok && status != responses.ItemStatus_completed.String() {
						fmt.Print(status + "...\n\n")
					}
					// 工具已调用并产出参数时，打印"completed!"与格式化参数 JSON
					if block.ServerToolCall.Arguments != nil {
						fmt.Print(responses.ItemStatus_completed.String() + "!\n\n")
						args, _ := sonic.MarshalIndent(block.ServerToolCall.Arguments, "", "  ")
						fmt.Println(string(args))
						lineLength = 0
					}

					lastBlockType = block.Type

				case schema.ContentBlockTypeServerToolResult:
					// 服务端工具结果：打印结果名与内容
					if lastBlockType != block.Type {
						printHeader(fmt.Sprintf("server tool result: %s", block.ServerToolResult.Name), "\033[32m")
						lineLength = 0
					}
					if block.ServerToolResult.Content != nil {
						res, _ := sonic.MarshalIndent(block.ServerToolResult.Content, "", "  ")
						fmt.Println(string(res))
						lineLength = 0
					}

					lastBlockType = block.Type

				case schema.ContentBlockTypeAssistantGenText:
					// 助手最终生成的文本
					if lastBlockType != block.Type {
						printHeader("assistant generated text", "\033[36m")
						lineLength = 0
					}

					lineLength = printWrapped(block.AssistantGenText.Text, lineLength)

					lastBlockType = block.Type
				}
			}
		}
	}()

	return ctx
}

// printWrapped 按显示宽度逐字符输出文本，超过 120 列自动换行。
// 中文字符按宽度 2 计算，避免中文被错误地过早/过晚换行。
// 参数:
//   - content: 要输出的文本
//   - currentLength: 当前行已累计的显示宽度
//
// 返回值: 输出完成后当前行的显示宽度
func printWrapped(content string, currentLength int) int {
	for _, r := range content {
		// 遇到换行符则重置行宽
		if r == '\n' {
			currentLength = 0
			fmt.Print(string(r))
			continue
		}

		// 中文字符显示宽度按 2 计
		w := 1
		if r > 127 {
			w = 2
		}

		// 超过 120 列时插入换行并重置宽度
		if currentLength+w > 120 {
			fmt.Print("\n")
			currentLength = 0
		}

		fmt.Print(string(r))
		currentLength += w
	}
	return currentLength
}

// printHeader 打印一个居中的区块标题（用于分隔不同类型的输出）。
// 参数:
//   - content: 标题文本
//   - color: ANSI 颜色码，如 "\033[36m"（青色）
func printHeader(content, color string) {
	const lineLength = 60
	separator := strings.Repeat("=", lineLength)

	contentLength := len(content)
	// 标题超过分隔线长度时直接整行打印，不做居中
	if contentLength >= lineLength {
		fmt.Printf("\n\n%s%s\n%s\n%s\033[0m\n\n", color, separator, content, separator)
		return
	}

	// 计算左填充使标题居中，右侧自然的补足空格
	padding := lineLength - contentLength
	leftPad := padding / 2

	padStr := strings.Repeat(" ", leftPad)

	fmt.Printf("\n\n%s%s\n%s%s\n%s\033[0m\n\n", color, separator, padStr, content, separator)
}
