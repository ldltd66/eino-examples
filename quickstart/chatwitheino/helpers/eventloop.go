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

// 本文件提供了 Agent 事件流的消费和展示辅助函数。
// PrintAndCollect 函数从 Agent 事件流中读取事件并打印到控制台，
// 同时收集助手回复文本和中断信息。
package helpers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
)

// PrintOptions 控制 PrintAndCollect 如何渲染 Agent 事件。
type PrintOptions struct {
	ShowToolCalls    bool
	ShowToolResults  bool
	CaptureInterrupt bool
	ToolResultMaxLen int
	Out              io.Writer
	Err              io.Writer
}

// PrintResult 包含从事件流中收集到的助手回复文本与中断信息。
type PrintResult struct {
	AssistantText string
	InterruptInfo *adk.InterruptInfo
}

// PrintAndCollect 消费并打印 Agent 事件流，同时收集助手回复文本。
// 处理逻辑：
//   - 工具结果事件：按 ShowToolResults 决定是否打印（结果超长时截断）
//   - 流式消息：实时打印增量文本，并可选打印工具调用信息；遇到模型重试时
//     回滚已打印内容等待重试后的新流
//   - 非流式消息：整段打印
//   - CaptureInterrupt 为真时捕获中断信息（审批等场景）不打印
func PrintAndCollect[M adk.MessageType](
	events *adk.AsyncIterator[*adk.TypedAgentEvent[M]],
	opts PrintOptions,
) (PrintResult, error) {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.Err
	if errOut == nil {
		errOut = os.Stderr
	}
	toolResultMaxLen := opts.ToolResultMaxLen
	if toolResultMaxLen == 0 {
		toolResultMaxLen = 200
	}

	var sb strings.Builder
	var interruptInfo *adk.InterruptInfo

	for {
		event, ok := events.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			if LogModelRetry(errOut, event.Err) {
				continue
			}
			return PrintResult{}, event.Err
		}

		if opts.CaptureInterrupt && event.Action != nil && event.Action.Interrupted != nil {
			interruptInfo = event.Action.Interrupted
			continue
		}

		if event.Output == nil || event.Output.MessageOutput == nil {
			continue
		}

		mv := event.Output.MessageOutput
		if msgops.VariantIsToolResult(mv) {
			content, _, _ := msgops.DrainToolResult(mv)
			if opts.ShowToolResults {
				fmt.Fprintf(out, "[tool result] %s\n", Truncate(content, toolResultMaxLen))
			}
			continue
		}

		if mv.IsStreaming {
			mv.MessageStream.SetAutomaticClose()
			var accumulatedToolCalls []msgops.ToolCall
			streamPrefix := sb.String()
			streamWillRetry := false
			for {
				frame, err := mv.MessageStream.Recv()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					if LogModelRetry(errOut, err) {
						sb.Reset()
						sb.WriteString(streamPrefix)
						accumulatedToolCalls = nil
						streamWillRetry = true
						break
					}
					return PrintResult{}, err
				}
				if msgops.IsNil(frame) {
					continue
				}
				if text := msgops.AssistantDeltaText(frame); text != "" {
					sb.WriteString(text)
					fmt.Fprint(out, text)
				}
				if opts.ShowToolCalls {
					if calls := msgops.ToolCalls(frame); len(calls) > 0 {
						accumulatedToolCalls = append(accumulatedToolCalls, calls...)
					}
				}
			}
			if streamWillRetry {
				continue
			}
			if opts.ShowToolCalls {
				for _, tc := range accumulatedToolCalls {
					if tc.Name != "" && tc.Args != "" {
						fmt.Fprintf(out, "\n[tool call] %s(%s)\n", tc.Name, tc.Args)
					}
				}
			}
			fmt.Fprintln(out)
			continue
		}

		if msgops.IsNil(mv.Message) {
			continue
		}
		content := msgops.AssistantText(mv.Message)
		sb.WriteString(content)
		fmt.Fprintln(out, content)
		if opts.ShowToolCalls {
			for _, tc := range msgops.ToolCalls(mv.Message) {
				fmt.Fprintf(out, "[tool call] %s(%s)\n", tc.Name, tc.Args)
			}
		}
	}

	return PrintResult{
		AssistantText: sb.String(),
		InterruptInfo: interruptInfo,
	}, nil
}

// Truncate 截断长字符串以适配控制台输出。
// 对 JSON 字符串先做压缩（去掉多余空白），保证窄终端中工具结果仍然可读。
func Truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if compacted := compactJSON(s); compacted != "" {
		s = compacted
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// compactJSON 压缩 JSON 字符串为单行紧凑格式，非 JSON 输入返回空串。
func compactJSON(s string) string {
	var result bytes.Buffer
	if err := json.Compact(&result, []byte(s)); err != nil {
		return ""
	}
	return result.String()
}
