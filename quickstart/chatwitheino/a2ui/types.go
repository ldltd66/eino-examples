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

// 本文件实现了 A2UI v0.8 协议规范子集所需的数据结构。
// A2UI 用于通过 JSONL/SSE 将 Agent 输出流式渲染到 Web UI，
// 包括渲染会话、组件更新、数据模型更新、删除表面和中断请求等消息类型。
package a2ui

import "encoding/json"

// Message 是 A2UI 的顶层信封结构。每条消息只填充其中一个字段。
type Message struct {
	BeginRendering   *BeginRenderingMsg   `json:"beginRendering,omitempty"`
	SurfaceUpdate    *SurfaceUpdateMsg    `json:"surfaceUpdate,omitempty"`
	DataModelUpdate  *DataModelUpdateMsg  `json:"dataModelUpdate,omitempty"`
	DeleteSurface    *DeleteSurfaceMsg    `json:"deleteSurface,omitempty"`
	InterruptRequest *InterruptRequestMsg `json:"interruptRequest,omitempty"`
}

// BeginRenderingMsg 标记一个渲染会话的开始。
type BeginRenderingMsg struct {
	SurfaceID string `json:"surfaceId"`
	Root      string `json:"root"`
}

// SurfaceUpdateMsg 在指定表面上新增或更新组件。
type SurfaceUpdateMsg struct {
	SurfaceID  string      `json:"surfaceId"`
	Components []Component `json:"components"`
}

// DataModelUpdateMsg 更新 Text 组件使用的数据绑定。
type DataModelUpdateMsg struct {
	SurfaceID string        `json:"surfaceId"`
	Contents  []DataContent `json:"contents"`
}

// DeleteSurfaceMsg 从渲染器中移除一个表面。
type DeleteSurfaceMsg struct {
	SurfaceID string `json:"surfaceId"`
}

// Component 是一个带名称的 UI 组件定义。
type Component struct {
	ID        string         `json:"id"`
	Component ComponentValue `json:"component"`
}

// ComponentValue 只持有一种组件类型。
type ComponentValue struct {
	Text   *TextComp   `json:"Text,omitempty"`
	Column *ColumnComp `json:"Column,omitempty"`
	Card   *CardComp   `json:"Card,omitempty"`
	Row    *RowComp    `json:"Row,omitempty"`
}

// TextComp 渲染文本。若设置了 DataKey，则从数据模型中取值。
type TextComp struct {
	Value     string `json:"value,omitempty"`
	DataKey   string `json:"dataKey,omitempty"`
	UsageHint string `json:"usageHint,omitempty"` // 取值："caption" | "body" | "title"
}

// ColumnComp 将其子组件垂直排布。
type ColumnComp struct {
	Children []string `json:"children"`
}

// CardComp 将子组件包装在卡片容器中。
type CardComp struct {
	Children []string `json:"children"`
}

// RowComp 将其子组件水平排布。
type RowComp struct {
	Children []string `json:"children"`
}

// DataContent 是供 DataModelUpdateMsg 使用的键值绑定。
type DataContent struct {
	Key         string `json:"key"`
	ValueString string `json:"valueString,omitempty"`
}

// InterruptRequestMsg 在 Agent 被中断等待人工审批时发送。
// 接收方应向用户展示描述信息，并回调审批决定。
type InterruptRequestMsg struct {
	InterruptID string `json:"interruptId"`
	Description string `json:"description"` // 人类可读的原因（来自中断的 Info）
}

// Encode 将 Message 序列化为 JSON，并以换行符结尾。
func Encode(msg Message) ([]byte, error) {
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
