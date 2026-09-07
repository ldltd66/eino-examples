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

// 本文件封装了 OpenAI 兼容模型的创建逻辑。
// 通过环境变量配置 API 密钥、模型名称和服务端地址，
// 兼容 OpenAI 官方 API 及其他兼容接口的服务（如 Azure OpenAI、代理服务等）。

package main

import (
	"context"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
)

// createOpenAIChatModel 创建并返回一个 OpenAI 兼容的聊天模型实例。
// 从环境变量读取配置：OPENAI_API_KEY、OPENAI_MODEL_NAME、OPENAI_BASE_URL。
// 返回值实现了 model.ToolCallingChatModel 接口，支持工具调用能力。
func createOpenAIChatModel(ctx context.Context) model.ToolCallingChatModel {
	key := os.Getenv("OPENAI_API_KEY")
	modelName := os.Getenv("OPENAI_MODEL_NAME")
	baseURL := os.Getenv("OPENAI_BASE_URL")
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL: baseURL,
		Model:   modelName,
		APIKey:  key,
	})
	if err != nil {
		log.Fatalf("create openai chat model failed, err=%v", err)
	}
	return chatModel
}
