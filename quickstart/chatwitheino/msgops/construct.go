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

// 本文件提供消息构造辅助函数，封装了 User / System / Assistant / ToolResult 消息的创建。
// 所有函数均支持 Message 和 AgenticMessage 两种泛型类型，自动适配底层消息结构。
package msgops

import (
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// ToolCall 包含示例所用的通用函数工具调用字段。
type ToolCall struct {
	ID    string
	Name  string
	Args  string
	Index int
}

// ToolResult 包含示例所用的通用函数工具结果字段。
type ToolResult struct {
	ID      string
	Name    string
	Content string
}

// NewUser 构造一条用户消息，根据消息类型自动选择 Message 或 AgenticMessage 格式。
func NewUser[M adk.MessageType](text string) M {
	if KindOf[M]() == KindAgentic {
		return any(schema.UserAgenticMessage(text)).(M)
	}
	return any(schema.UserMessage(text)).(M)
}

// NewSystem 构造一条系统消息。
func NewSystem[M adk.MessageType](text string) M {
	if KindOf[M]() == KindAgentic {
		return any(schema.SystemAgenticMessage(text)).(M)
	}
	return any(schema.SystemMessage(text)).(M)
}

// NewAssistant 构造一条助手消息，可附带函数工具调用信息。
// AgenticMessage 使用 ContentBlocks 结构，传统 Message 使用 ToolCall 切片。
func NewAssistant[M adk.MessageType](text string, calls []ToolCall) M {
	if KindOf[M]() == KindAgentic {
		blocks := make([]*schema.ContentBlock, 0, len(calls)+1)
		if text != "" {
			blocks = append(blocks, normalizeAgenticContentBlock(schema.NewContentBlock(&schema.AssistantGenText{Text: text})))
		}
		for _, call := range calls {
			blocks = append(blocks, normalizeAgenticContentBlock(schema.NewContentBlock(&schema.FunctionToolCall{
				CallID:    call.ID,
				Name:      call.Name,
				Arguments: call.Args,
			})))
		}
		return any(&schema.AgenticMessage{
			Role:          schema.AgenticRoleTypeAssistant,
			ContentBlocks: blocks,
		}).(M)
	}

	schemaCalls := make([]schema.ToolCall, 0, len(calls))
	for _, call := range calls {
		idx := call.Index
		schemaCalls = append(schemaCalls, schema.ToolCall{
			ID:       call.ID,
			Index:    &idx,
			Function: schema.FunctionCall{Name: call.Name, Arguments: call.Args},
		})
	}
	return any(schema.AssistantMessage(text, schemaCalls)).(M)
}

// NewToolResult 构造一条工具执行结果消息。
func NewToolResult[M adk.MessageType](id, name, content string) M {
	if KindOf[M]() == KindAgentic {
		var blocks []*schema.FunctionToolResultContentBlock
		if content != "" {
			blocks = []*schema.FunctionToolResultContentBlock{{
				Type: schema.FunctionToolResultContentBlockTypeText,
				Text: &schema.UserInputText{Text: content},
			}}
		}
		return any(&schema.AgenticMessage{
			Role: schema.AgenticRoleTypeUser,
			ContentBlocks: []*schema.ContentBlock{
				schema.NewContentBlock(&schema.FunctionToolResult{
					CallID:  id,
					Name:    name,
					Content: blocks,
				}),
			},
		}).(M)
	}
	return any(schema.ToolMessage(content, id, schema.WithToolName(name))).(M)
}
