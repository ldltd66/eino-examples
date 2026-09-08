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

// Package infra 封装 Deer-Go 的底层基础设施：
// 大模型实例初始化（llms.go）、MCP 客户端加载（mcp.go）、链路追踪（tracing.go）、
// 流式事件回调（logger.go）与提示词模板加载（template.go）。
package infra

import (
	"context"

	"github.com/cloudwego/eino-ext/components/model/openai"
	openai3 "github.com/cloudwego/eino-ext/libs/acl/openai"
	"github.com/eino-contrib/jsonschema"

	"github.com/cloudwego/eino-examples/flow/agent/deer-go/biz/model"
	"github.com/cloudwego/eino-examples/flow/agent/deer-go/conf"
)

// 全局共享的模型实例：
//   - ChatModel: 通用对话模型（各 Agent 回复、工具调用）
//   - PlanModel: 带 JSON Schema 约束的模型，用于产出结构化 Plan
var (
	ChatModel *openai.ChatModel
	PlanModel *openai.ChatModel
)

// InitModel 根据 conf.Config.Model 配置初始化全局模型实例。
// ChatModel 使用默认对话模型；PlanModel 额外配置了
// json_schema 格式的 ResponseFormat（对应 model.Plan 结构），
// 用于确保规划器输出符合 Plan 结构的 JSON。
func InitModel() {
	config := &openai.ChatModelConfig{
		BaseURL: conf.Config.Model.BaseURL,
		APIKey:  conf.Config.Model.APIKey,
		Model:   conf.Config.Model.DefaultModel,
	}
	ChatModel, _ = openai.NewChatModel(context.Background(), config)
	planSchema := jsonschema.Reflect(&model.Plan{})

	planconfig := &openai.ChatModelConfig{
		BaseURL: conf.Config.Model.BaseURL,
		APIKey:  conf.Config.Model.APIKey,
		Model:   conf.Config.Model.DefaultModel,
		ResponseFormat: &openai3.ChatCompletionResponseFormat{
			Type: openai3.ChatCompletionResponseFormatTypeJSONSchema,
			JSONSchema: &openai3.ChatCompletionResponseFormatJSONSchema{
				Name:       "plan",
				Strict:     false,
				JSONSchema: planSchema,
			},
		},
	}
	PlanModel, _ = openai.NewChatModel(context.Background(), planconfig)
}
