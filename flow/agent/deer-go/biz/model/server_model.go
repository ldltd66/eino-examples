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

package model

import (
	"github.com/cloudwego/eino/schema"
)

// ChatRequest 是 POST /api/chat/stream 接口的请求体。
// 字段说明：
//   - Messages: 对话历史消息
//   - Debug: 是否开启调试模式
//   - ThreadID: 会话线程 ID（用于 Checkpoint 恢复）
//   - MaxPlanIterations / MaxStepNum: 覆盖默认的多 Agent 运行参数
//   - AutoAcceptedPlan: 是否自动接受计划（跳过人工确认）
//   - InterruptFeedback: 上一轮中断时用户给出的反馈
//   - MCPSettings: MCP 相关设置
//   - EnableBackgroundInvestigation: 是否开启背景调查
type ChatRequest struct {
	Messages                      []*schema.Message      `json:"messages,omitempty" form:"messages"`
	Debug                         bool                   `json:"debug,omitempty" form:"debug"`
	ThreadID                      string                 `json:"thread_id,omitempty" form:"thread_id"`
	MaxPlanIterations             int                    `json:"max_plan_iterations,omitempty" form:"max_plan_iterations"`
	MaxStepNum                    int                    `json:"max_step_num,omitempty" form:"max_step_num"`
	AutoAcceptedPlan              bool                   `json:"auto_accepted_plan,omitempty" form:"auto_accepted_plan"`
	InterruptFeedback             string                 `json:"interrupt_feedback,omitempty" form:"interrupt_feedback"`
	MCPSettings                   map[string]interface{} `json:"mcp_settings,omitempty" form:"mcp_settings"`
	EnableBackgroundInvestigation bool                   `json:"enable_background_investigation,omitempty" form:"enable_background_investigation"`
}

// ToolResp 表示一次完整输出中的工具调用信息（参数为对象）。
type ToolResp struct {
	ID   string         `json:"id,omitempty" form:"id,omitempty"`     // 工具调用 ID
	Type string         `json:"type,omitempty" form:"type,omitempty"` // 工具调用类型
	Name string         `json:"name,omitempty" form:"name,omitempty"` // 工具名称
	Args map[string]any `json:"args,omitempty" form:"args,omitempty"` // 工具参数
}

// ToolChunkResp 表示流式输出中的一个工具调用分片（参数为 JSON 字符串，可能不完整）。
type ToolChunkResp struct {
	ID   string `json:"id,omitempty" form:"id,omitempty"`     // 工具调用 ID
	Type string `json:"type,omitempty" form:"type,omitempty"` // 工具调用类型
	Name string `json:"name,omitempty" form:"name,omitempty"` // 工具名称
	Args string `json:"args,omitempty" form:"args,omitempty"` // 工具参数（流式分片）
}

// ChatResp 是 SSE 流式响应中的一条数据单元，用于回传给前端逐步渲染。
// 字段说明：
//   - ThreadID / Agent / ID / Role: 会话与消息元信息
//   - Content: 文本内容分片
//   - FinishReason: 结束原因（如 stop/tool_calls）
//   - Options: 附加选项（如人机交互的可选项）
//   - ToolCallID / ToolCalls: 工具调用信息
//   - ToolCallChunks: 流式工具调用分片
//   - MessageChunks: 追加的其它分片数据（通用载体）
type ChatResp struct {
	ThreadID       string                   `json:"thread_id,omitempty" form:"thread_id"`
	Agent          string                   `json:"agent,omitempty" form:"agent"`
	ID             string                   `json:"id,omitempty" form:"id"`
	Role           string                   `json:"role,omitempty" form:"role"`
	Content        string                   `json:"content,omitempty" form:"content"`
	FinishReason   string                   `json:"finish_reason,omitempty" form:"finish_reason"`
	Options        []map[string]interface{} `json:"options,omitempty" form:"options"`
	ToolCallID     string                   `json:"tool_call_id,omitempty" form:"tool_call_id"`
	ToolCalls      []ToolResp               `json:"tool_calls,omitempty" form:"tool_calls"`
	ToolCallChunks []ToolChunkResp          `json:"tool_call_chunks,omitempty" form:"tool_call_chunks"`
	MessageChunks  any                      `json:"message_chunks,omitempty" form:"message_chunks"`
}
