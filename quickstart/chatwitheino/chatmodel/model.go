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

// 本文件封装了多种 ChatModel 提供方的创建逻辑。
// 通过环境变量 MODEL_TYPE 切换不同的模型提供方（OpenAI / Ark / AgenticOpenAI / AgenticArk），
// 同时支持传统 Message 和 AgenticMessage 两种消息类型。
package chatmodel

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino-ext/components/model/agenticopenai"
	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	openairesponses "github.com/openai/openai-go/v3/responses"
	arkModel "github.com/volcengine/volcengine-go-sdk/service/arkruntime/model"
)

// NewModel 根据泛型参数 M 创建匹配的模型实例。
// 当 M 为 *schema.AgenticMessage 时创建 AgenticModel，否则创建 ToolCallingChatModel。
// 调用方通过泛型选择消息类型边界，MODEL_TYPE 环境变量选择具体的模型提供方。
func NewModel[M adk.MessageType](ctx context.Context) (einomodel.BaseModel[M], error) {
	var zero M
	switch any(zero).(type) {
	case *schema.AgenticMessage:
		cm, err := newAgenticModel(ctx)
		if err != nil {
			return nil, err
		}
		return any(cm).(einomodel.BaseModel[M]), nil
	default:
		cm, err := newChatModel(ctx)
		if err != nil {
			return nil, err
		}
		return any(cm).(einomodel.BaseModel[M]), nil
	}
}

// newChatModel 创建传统的 ToolCallingChatModel 实例。
// 根据 MODEL_TYPE 环境变量选择 OpenAI 或 Ark 提供方。
func newChatModel(ctx context.Context) (einomodel.ToolCallingChatModel, error) {
	modelType := strings.ToLower(os.Getenv("MODEL_TYPE"))
	if modelType == "ark" {
		return ark.NewChatModel(ctx, &ark.ChatModelConfig{
			APIKey:  os.Getenv("ARK_API_KEY"),
			Model:   firstEnv("ARK_MODEL", "ARK_MODEL_ID"),
			BaseURL: os.Getenv("ARK_BASE_URL"),
			Thinking: &arkModel.Thinking{
				Type: arkModel.ThinkingTypeDisabled,
			},
		})
	}

	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:  os.Getenv("OPENAI_API_KEY"),
		Model:   firstEnv("OPENAI_MODEL", "OPENAI_MODEL_ID"),
		BaseURL: os.Getenv("OPENAI_BASE_URL"),
		ByAzure: os.Getenv("OPENAI_BY_AZURE") == "true",
	})
}

// newAgenticModel 创建支持 Agentic API 的模型实例（支持推理块、结构化输出等高级特性）。
// 默认超时时间为 3 分钟，适用于需要较长时间推理的复杂 Agent 场景。
func newAgenticModel(ctx context.Context) (einomodel.AgenticModel, error) {
	modelType := strings.ToLower(os.Getenv("MODEL_TYPE"))
	timeout := 3 * time.Minute
	if modelType == "ark" {
		return agenticark.New(ctx, &agenticark.Config{
			APIKey:  os.Getenv("ARK_API_KEY"),
			Model:   firstEnv("ARK_MODEL", "ARK_MODEL_ID"),
			BaseURL: os.Getenv("ARK_BASE_URL"),
			Timeout: &timeout,
		})
	}

	return agenticopenai.New(ctx, &agenticopenai.Config{
		APIKey:  os.Getenv("OPENAI_API_KEY"),
		Model:   firstEnv("OPENAI_MODEL", "OPENAI_MODEL_ID"),
		BaseURL: os.Getenv("OPENAI_BASE_URL"),
		ByAzure: os.Getenv("OPENAI_BY_AZURE") == "true",
		Timeout: &timeout,
		Include: []openairesponses.ResponseIncludable{
			openairesponses.ResponseIncludableReasoningEncryptedContent,
		},
	})
}

// firstEnv 返回第一个非空的环境变量值，用于支持多个可能的环境变量名称。
func firstEnv(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}
