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

// 本文件提供消息规范化函数，确保消息在会话存储和模型输入之间的一致性。
// 主要处理 AgenticMessage 中模型提供方附加的元数据（如 Ark/OpenAI 的 item ID），
// 在持久化时保留这些 ID，在输入模型时清理流式元数据。
package msgops

import (
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

const (
	arkItemIDKey        = "ark-item-id"
	arkItemStatusKey    = "ark-item-status"
	openAIItemIDKey     = "openai-item-id"
	openAIItemStatusKey = "openai-item-status"
	itemStatusCompleted = "completed"
)

// NormalizeForSession 对 AgenticMessage 进行规范化处理，使其适合 JSONL 会话存储。
// 保留模型提供方的 item ID（用于后续重放），清除流式元数据（StreamingMeta），并为内容块添加 completed 状态。
// 对于传统 Message 类型则原样返回。
func NormalizeForSession[M adk.MessageType](msg M) M {
	if KindOf[M]() != KindAgentic {
		return msg
	}
	agenticMsg, ok := any(msg).(*schema.AgenticMessage)
	if !ok || agenticMsg == nil {
		return msg
	}
	return any(normalizeAgenticMessage(agenticMsg)).(M)
}

// NormalizeMessagesForModelInput 在将存储的消息传递给 Runner/ChatModel 之前进行规范化。
// 当前与 NormalizeForSession 逻辑相同，保持边界分离便于后续适配模型输入规则变更。
func NormalizeMessagesForModelInput[M adk.MessageType](messages []M) []M {
	out := make([]M, 0, len(messages))
	for _, msg := range messages {
		out = append(out, NormalizeForSession(msg))
	}
	return out
}

func normalizeAgenticMessage(msg *schema.AgenticMessage) *schema.AgenticMessage {
	if msg == nil {
		return nil
	}

	out := &schema.AgenticMessage{
		Role:          msg.Role,
		ContentBlocks: make([]*schema.ContentBlock, 0, len(msg.ContentBlocks)),
		Extra:         cloneMap(msg.Extra),
	}

	for _, block := range msg.ContentBlocks {
		normalized := normalizeAgenticContentBlock(block)
		if normalized != nil {
			out.ContentBlocks = append(out.ContentBlocks, normalized)
		}
	}

	return out
}

func normalizeAgenticContentBlock(block *schema.ContentBlock) *schema.ContentBlock {
	if block == nil {
		return nil
	}

	out := *block
	out.Extra = normalizeAgenticBlockExtra(block.Type, block.Extra)
	out.StreamingMeta = nil
	return &out
}

func normalizeAgenticBlockExtra(blockType schema.ContentBlockType, extra map[string]any) map[string]any {
	out := make(map[string]any, len(extra)+2)
	for k, v := range extra {
		out[k] = v
	}

	if needsCompletedStatus(blockType) {
		out[arkItemStatusKey] = itemStatusCompleted
		out[openAIItemStatusKey] = itemStatusCompleted
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func needsCompletedStatus(blockType schema.ContentBlockType) bool {
	switch blockType {
	case schema.ContentBlockTypeReasoning,
		schema.ContentBlockTypeAssistantGenText,
		schema.ContentBlockTypeFunctionToolCall:
		return true
	default:
		return false
	}
}

func cloneMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
