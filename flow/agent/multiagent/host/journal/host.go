/*
 * Copyright 2024 CloudWeGo Authors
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

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/flow/agent/multiagent/host"
)

// newHost 创建多智能体的"宿主"（Host）。
// 宿主负责理解用户意图，并将任务转交给合适的专家（Specialist）。
// 参数:
//   - ctx: 上下文
//   - baseURL: 模型的 Base URL
//   - apiKey: 模型的 API Key
//   - modelName: 模型名称
//
// 返回值:
//   - *host.Host: 配置好 ToolCallingModel 与系统提示词的 Host 实例
//   - error: 模型创建失败时返回错误
func newHost(ctx context.Context, baseURL, apiKey, modelName string) (*host.Host, error) {
	// 创建宿主使用的工具调用聊天模型（OpenAI 兼容接口）
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL: baseURL,
		Model:   modelName,
		APIKey:  apiKey,
	})
	if err != nil {
		return nil, err
	}

	// 宿主系统提示词：代表用户读写日记，回答时始终基于日记内容
	return &host.Host{
		ToolCallingModel: chatModel,
		SystemPrompt:     "You can read and write journal on behalf of the user. When user asks a question, always answer with journal content.",
	}, nil
}
