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

// 本文件实现 A2UI 事件流的转换和输出逻辑。
// 将 Agent 产生的事件流转换成 A2UI JSONL 消息写入目标 writer，
// 支持流式文本、工具调用/结果、人工审批中断等场景的 UI 渲染。
package a2ui

import (
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/helpers"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
)

// RenderHistory 将 beginRendering 和历史记录 surfaceUpdate 消息写入 w。
// 不运行 Agent，用于选中会话时填充聊天窗口的既有消息。
func RenderHistory[M adk.MessageType](w io.Writer, sessionID string, history []M) error {
	surfaceID := "chat-" + sessionID
	rootChildren := make([]string, 0, len(history))
	for i := range history {
		rootChildren = append(rootChildren, fmt.Sprintf("msg-%d-card", i))
	}
	if err := emit(w, Message{
		BeginRendering: &BeginRenderingMsg{SurfaceID: surfaceID, Root: "root-col"},
	}); err != nil {
		return err
	}
	return emitHistory(w, surfaceID, history, rootChildren)
}

// StreamToWriter 将 Agent 事件流转换为 A2UI JSONL 消息写入 w。
// 返回值包括：
//   - lastContent：最后一条助手文本回复内容
//   - intermediates：所有中间消息（助手工具调用消息和工具结果），用于会话持久化
//   - interruptID：若 Agent 因等待人工审批而暂停则非空
//   - msgIdx：最终的 A2UI 组件序号
//   - err：事件流处理错误
func StreamToWriter[M adk.MessageType](w io.Writer, sessionID string, history []M, events *adk.AsyncIterator[*adk.TypedAgentEvent[M]]) (string, []M, string, int, error) {
	surfaceID := "chat-" + sessionID

	rootChildren := make([]string, 0, len(history))
	for i := range history {
		rootChildren = append(rootChildren, fmt.Sprintf("msg-%d-card", i))
	}

	if err := emit(w, Message{
		BeginRendering: &BeginRenderingMsg{SurfaceID: surfaceID, Root: "root-col"},
	}); err != nil {
		return "", nil, "", 0, err
	}
	if err := emitHistory(w, surfaceID, history, rootChildren); err != nil {
		return "", nil, "", 0, err
	}

	msgIdx := len(history)
	lastContent, intermediates, interruptID, err := streamEvents(w, surfaceID, &rootChildren, &msgIdx, events)
	return lastContent, intermediates, interruptID, msgIdx, err
}

// StreamContinue 在不重置客户端 UI 的情况下恢复中断的流。
// 从 startMsgIdx 位置继续，向现有组件树追加新的组件。
func StreamContinue[M adk.MessageType](w io.Writer, sessionID string, startMsgIdx int, events *adk.AsyncIterator[*adk.TypedAgentEvent[M]]) (string, string, int, error) {
	surfaceID := "chat-" + sessionID

	// 重建 rootChildren，使其与客户端当前的组件树一致。
	rootChildren := make([]string, startMsgIdx)
	for i := range rootChildren {
		rootChildren[i] = fmt.Sprintf("msg-%d-card", i)
	}

	msgIdx := startMsgIdx
	lastContent, _, interruptID, err := streamEvents(w, surfaceID, &rootChildren, &msgIdx, events)
	return lastContent, interruptID, msgIdx, err
}

// streamEvents 是 StreamToWriter 和 StreamContinue 共用的事件处理循环。
// 处理不同类型的事件：工具结果、流式文本、静态消息、中断和退出。
func streamEvents[M adk.MessageType](w io.Writer, surfaceID string, rootChildren *[]string, msgIdx *int, events *adk.AsyncIterator[*adk.TypedAgentEvent[M]]) (string, []M, string, error) {
	var lastContent strings.Builder
	var interruptID string
	var intermediates []M

	// writerBroken 在 SSE 写入失败时置为 true（例如浏览器在抢占期间中止了
	// fetch）。为 true 后我们不再向 UI 写入，但仍继续消费事件，
	// 以便完整累积中间结果用于会话持久化。
	writerBroken := false

	for {
		event, ok := events.Next()
		if !ok {
			log.Printf("[a2ui] event stream ended (iterator exhausted)")
			break
		}

		if event.Err != nil {
			if helpers.IsModelRetryInProgress(event.Err) {
				log.Printf("[a2ui] model retry: %v", event.Err)
				if !writerBroken {
					_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "retrying", event.Err.Error())
				}
				continue
			}
			log.Printf("[a2ui] event error: %v", event.Err)
			if !writerBroken {
				_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "error", event.Err.Error())
			}
			return lastContent.String(), intermediates, "", event.Err
		}

		// 检测中断：Agent 已暂停，等待人工输入。
		if event.Action != nil && event.Action.Interrupted != nil {
			ictxs := event.Action.Interrupted.InterruptContexts
			var desc string
			for _, ic := range ictxs {
				if ic.IsRootCause {
					interruptID = ic.ID
					desc = fmt.Sprintf("%v", ic.Info)
					break
				}
			}
			if interruptID == "" && len(ictxs) > 0 {
				interruptID = ictxs[0].ID
				desc = fmt.Sprintf("%v", ictxs[0].Info)
			}
			log.Printf("[a2ui] interrupt: id=%s desc=%q", interruptID, desc)
			if !writerBroken {
				_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "approval needed", desc)
				_ = emit(w, Message{
					InterruptRequest: &InterruptRequestMsg{
						InterruptID: interruptID,
						Description: desc,
					},
				})
			}
			break
		}

		hasOutput := event.Output != nil && event.Output.MessageOutput != nil
		hasExit := event.Action != nil && event.Action.Exit
		log.Printf("[a2ui] event: hasOutput=%v hasExit=%v", hasOutput, hasExit)

		if !hasOutput {
			if hasExit {
				log.Printf("[a2ui] exit (no output)")
				break
			}
			continue
		}

		mo := event.Output.MessageOutput
		log.Printf("[a2ui] message output: role=%q isStreaming=%v hasStream=%v hasMessage=%v",
			msgops.VariantRoleLabel(mo), mo.IsStreaming, mo.MessageStream != nil, !msgops.IsNil(mo.Message))

		if msgops.VariantIsToolResult(mo) {
			content, toolCallID, toolName := msgops.DrainToolResult(mo)
			log.Printf("[a2ui] tool result (%d chars): %.200s", len(content), content)
			if !writerBroken {
				_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "tool result", content)
			}
			intermediates = append(intermediates, msgops.NewToolResult[M](toolCallID, toolName, content))
			continue
		}

		if mo.IsStreaming && mo.MessageStream != nil {
			textIdx := *msgIdx
			cardID := fmt.Sprintf("msg-%d-card", textIdx)
			colID := fmt.Sprintf("msg-%d-col", textIdx)
			roleID := fmt.Sprintf("msg-%d-role", textIdx)
			contentID := fmt.Sprintf("msg-%d-content", textIdx)
			dataKey := fmt.Sprintf("%s/msg-%d", surfaceID, textIdx)

			nameByIdx := map[int]string{}
			idByIdx := map[int]string{}
			argsByIdx := map[int]*strings.Builder{}
			var tcOrder []int
			seenTCIdx := map[int]bool{}

			var shellEmitted bool
			var accContent strings.Builder
			var chunks []M
			streamWillRetry := false

			for {
				chunk, recvErr := mo.MessageStream.Recv()
				if errors.Is(recvErr, io.EOF) {
					break
				}
				if recvErr != nil {
					if helpers.IsModelRetryInProgress(recvErr) {
						streamWillRetry = true
						log.Printf("[a2ui] stream retry: %v", recvErr)
						if !writerBroken {
							_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "retrying", recvErr.Error())
						}
						break
					}
					log.Printf("[a2ui] stream recv error: %v", recvErr)
					break
				}
				chunks = append(chunks, chunk)

				for _, tc := range msgops.ToolCalls(chunk) {
					idx := tc.Index
					if !seenTCIdx[idx] {
						seenTCIdx[idx] = true
						tcOrder = append(tcOrder, idx)
					}
					if tc.Name != "" && nameByIdx[idx] == "" {
						nameByIdx[idx] = tc.Name
					}
					if tc.ID != "" && idByIdx[idx] == "" {
						idByIdx[idx] = tc.ID
					}
					if tc.Args != "" {
						if argsByIdx[idx] == nil {
							argsByIdx[idx] = &strings.Builder{}
						}
						argsByIdx[idx].WriteString(tc.Args)
					}
				}

				text := msgops.AssistantDeltaText(chunk)
				if text == "" {
					continue
				}
				accContent.WriteString(text)
				if writerBroken {
					continue
				}
				if !shellEmitted {
					*rootChildren = append(*rootChildren, cardID)
					*msgIdx++
					if shellErr := emitMessageShell(w, surfaceID, *rootChildren, cardID, colID, roleID, contentID, dataKey, msgops.VariantRoleLabel(mo)); shellErr != nil {
						log.Printf("[a2ui] SSE writer broken, continuing for persistence: %v", shellErr)
						writerBroken = true
					} else {
						shellEmitted = true
					}
				}
				if !writerBroken {
					if dataErr := emitDataUpdate(w, surfaceID, dataKey, accContent.String()); dataErr != nil {
						log.Printf("[a2ui] SSE writer broken, continuing for persistence: %v", dataErr)
						writerBroken = true
					}
				}
			}
			if streamWillRetry {
				continue
			}

			var toolCalls []msgops.ToolCall
			for _, i := range tcOrder {
				name := nameByIdx[i]
				if name == "" {
					continue
				}
				args := ""
				if ab := argsByIdx[i]; ab != nil {
					args = ab.String()
				}
				toolCalls = append(toolCalls, msgops.ToolCall{
					ID:    idByIdx[i],
					Name:  name,
					Args:  args,
					Index: i,
				})
			}
			log.Printf("[a2ui] assistant stream: content=%d chars toolCalls=%d", accContent.Len(), len(toolCalls))

			if !writerBroken {
				for _, tc := range toolCalls {
					log.Printf("[a2ui] tool call: %s args=%s", tc.Name, tc.Args)
					_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "tool call", formatToolCall(tc))
				}
			}
			if shellEmitted || accContent.Len() > 0 {
				lastContent.Reset()
				lastContent.WriteString(accContent.String())
			}
			if shellEmitted || accContent.Len() > 0 || len(toolCalls) > 0 || len(chunks) > 0 {
				if merged, mergeErr := msgops.ConcatChunks(chunks); mergeErr == nil && msgops.HasContent(merged) {
					intermediates = append(intermediates, merged)
				} else if shellEmitted || accContent.Len() > 0 || len(toolCalls) > 0 {
					if mergeErr != nil {
						log.Printf("[a2ui] failed to concat stream chunks, falling back to assistant text: %v", mergeErr)
					}
					intermediates = append(intermediates, msgops.NewAssistant[M](accContent.String(), toolCalls))
				}
			}
		} else if !msgops.IsNil(mo.Message) {
			msg := mo.Message
			content := msgops.AssistantText(msg)
			toolCalls := msgops.ToolCalls(msg)
			log.Printf("[a2ui] assistant message: content=%d chars toolCalls=%d", len(content), len(toolCalls))

			if !writerBroken {
				for _, tc := range toolCalls {
					log.Printf("[a2ui] tool call: %s args=%s", tc.Name, tc.Args)
					_ = emitToolChip(w, surfaceID, rootChildren, msgIdx, "tool call", formatToolCall(tc))
				}
				if content != "" {
					if err := emitTextCard(w, surfaceID, rootChildren, msgIdx, msgops.RoleLabel(msg), content); err != nil {
						log.Printf("[a2ui] SSE writer broken, continuing for persistence: %v", err)
						writerBroken = true
					}
				}
			}
			if content != "" {
				lastContent.Reset()
				lastContent.WriteString(content)
			}
			if content != "" || len(toolCalls) > 0 || msgops.HasContent(msg) {
				intermediates = append(intermediates, msg)
			}
		} else {
			log.Printf("[a2ui] assistant event with no stream and no message (skipped)")
		}

		if hasExit {
			log.Printf("[a2ui] exit (after output)")
			break
		}
	}

	return lastContent.String(), intermediates, interruptID, nil
}

// formatToolCall 格式化函数工具调用用于组件展示。
func formatToolCall(tc msgops.ToolCall) string {
	text := "🔧 " + tc.Name
	if tc.Args != "" {
		args := tc.Args
		if len([]rune(args)) > 400 {
			args = string([]rune(args)[:400]) + "…"
		}
		text += "\n" + args
	}
	return text
}

// emitTextCard 发出包含完整内容的文本卡片（非流式路径）。
func emitTextCard(w io.Writer, surfaceID string, rootChildren *[]string, msgIdx *int, roleLabel, content string) error {
	idx := *msgIdx
	cardID := fmt.Sprintf("msg-%d-card", idx)
	colID := fmt.Sprintf("msg-%d-col", idx)
	roleID := fmt.Sprintf("msg-%d-role", idx)
	contentID := fmt.Sprintf("msg-%d-content", idx)
	dataKey := fmt.Sprintf("%s/msg-%d", surfaceID, idx)

	*rootChildren = append(*rootChildren, cardID)
	*msgIdx++

	if err := emitMessageShell(w, surfaceID, *rootChildren, cardID, colID, roleID, contentID, dataKey, roleLabel); err != nil {
		return err
	}
	return emitDataUpdate(w, surfaceID, dataKey, content)
}

// emitToolChip 发出一个紧凑的单行组件，用于展示工具调用或工具结果。
// 长内容会被截断；审批请求卡片不截断，用户需要完整上下文做决策。
func emitToolChip(w io.Writer, surfaceID string, rootChildren *[]string, msgIdx *int, kind, text string) error {
	idx := *msgIdx
	cardID := fmt.Sprintf("msg-%d-card", idx)
	colID := fmt.Sprintf("msg-%d-col", idx)
	labelID := fmt.Sprintf("msg-%d-label", idx)
	textID := fmt.Sprintf("msg-%d-text", idx)

	*rootChildren = append(*rootChildren, cardID)
	*msgIdx++

	// 截断过长的工具输出，保持界面整洁。
	// 审批卡片永不截断——用户需要完整上下文来做决策。
	display := text
	if kind != "approval needed" && len([]rune(display)) > 300 {
		display = string([]rune(display)[:300]) + "…"
	}

	return emit(w, Message{
		SurfaceUpdate: &SurfaceUpdateMsg{
			SurfaceID: surfaceID,
			Components: []Component{
				{ID: "root-col", Component: ComponentValue{Column: &ColumnComp{Children: append([]string{}, *rootChildren...)}}},
				{ID: cardID, Component: ComponentValue{Card: &CardComp{Children: []string{colID}}}},
				{ID: colID, Component: ComponentValue{Column: &ColumnComp{Children: []string{labelID, textID}}}},
				{ID: labelID, Component: ComponentValue{Text: &TextComp{Value: kind, UsageHint: "caption"}}},
				{ID: textID, Component: ComponentValue{Text: &TextComp{Value: display, UsageHint: "body"}}},
			},
		},
	})
}

// emitHistory 将历史消息序列化为 A2UI 组件树。
func emitHistory[M adk.MessageType](w io.Writer, surfaceID string, history []M, rootChildren []string) error {
	comps := []Component{
		{ID: "root-col", Component: ComponentValue{Column: &ColumnComp{Children: append([]string{}, rootChildren...)}}},
	}
	for i, msg := range history {
		cardID := fmt.Sprintf("msg-%d-card", i)
		colID := fmt.Sprintf("msg-%d-col", i)
		roleID := fmt.Sprintf("msg-%d-role", i)
		contentID := fmt.Sprintf("msg-%d-content", i)

		label := msgops.RoleLabel(msg)
		body := msgops.Text(msg)
		if results := msgops.ToolResults(msg); len(results) > 0 {
			label = "tool result"
			body = results[0].Content
		} else if calls := msgops.ToolCalls(msg); len(calls) > 0 && body == "" {
			label = "tool call"
			body = formatToolCall(calls[0])
		}

		comps = append(comps,
			Component{ID: cardID, Component: ComponentValue{Card: &CardComp{Children: []string{colID}}}},
			Component{ID: colID, Component: ComponentValue{Column: &ColumnComp{Children: []string{roleID, contentID}}}},
			Component{ID: roleID, Component: ComponentValue{Text: &TextComp{Value: label, UsageHint: "caption"}}},
			Component{ID: contentID, Component: ComponentValue{Text: &TextComp{Value: body, UsageHint: "body"}}},
		)
	}
	return emit(w, Message{SurfaceUpdate: &SurfaceUpdateMsg{SurfaceID: surfaceID, Components: comps}})
}

// emitMessageShell 发出一个带数据绑定的消息卡片框架，文本内容通过后续 DataModelUpdate 填充。
func emitMessageShell(w io.Writer, surfaceID string, rootChildren []string, cardID, colID, roleID, contentID, dataKey, roleLabel string) error {
	return emit(w, Message{
		SurfaceUpdate: &SurfaceUpdateMsg{
			SurfaceID: surfaceID,
			Components: []Component{
				{ID: "root-col", Component: ComponentValue{Column: &ColumnComp{Children: append([]string{}, rootChildren...)}}},
				{ID: cardID, Component: ComponentValue{Card: &CardComp{Children: []string{colID}}}},
				{ID: colID, Component: ComponentValue{Column: &ColumnComp{Children: []string{roleID, contentID}}}},
				{ID: roleID, Component: ComponentValue{Text: &TextComp{Value: roleLabel, UsageHint: "caption"}}},
				{ID: contentID, Component: ComponentValue{Text: &TextComp{DataKey: dataKey, UsageHint: "body"}}},
			},
		},
	})
}

// emitDataUpdate 发出数据模型更新消息，绑定指定 key 的文本内容。
func emitDataUpdate(w io.Writer, surfaceID, dataKey, content string) error {
	return emit(w, Message{
		DataModelUpdate: &DataModelUpdateMsg{
			SurfaceID: surfaceID,
			Contents:  []DataContent{{Key: dataKey, ValueString: content}},
		},
	})
}

// emit 将 A2UI 消息编码为 JSONL 并写入 w。
func emit(w io.Writer, msg Message) error {
	data, err := Encode(msg)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}
