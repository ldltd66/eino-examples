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

// 文件功能说明：
// 本文件提供了 eino ADK 示例项目通用的模型创建工具函数。
// 它封装了两种主流 LLM 提供商的 ChatModel 初始化逻辑：
// 1. Ark（火山引擎方舟）：通过 MODEL_TYPE=ark 环境变量启用
// 2. OpenAI（含 Azure OpenAI）：默认情况下的模型提供方
//
// 模型选择策略：
// 读取环境变量 MODEL_TYPE，若值为 "ark" 则创建 Ark 模型，
// 否则默认创建 OpenAI 兼容模型。
//
// 相关环境变量：
// - MODEL_TYPE: 模型类型（"ark" 或其他）
// - ARK_API_KEY / ARK_MODEL / ARK_BASE_URL: Ark 模型配置
// - OPENAI_API_KEY / OPENAI_MODEL / OPENAI_BASE_URL: OpenAI 模型配置
// - OPENAI_BY_AZURE: 是否使用 Azure OpenAI（"true" 启用）
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/ark: Ark 模型适配器
// - github.com/cloudwego/eino-ext/components/model/openai: OpenAI 模型适配器
// - github.com/cloudwego/eino/callbacks: 回调机制
// - github.com/cloudwego/eino/components/model: 模型接口
// - github.com/cloudwego/eino/utils/callbacks: 回调工具

package model

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	cbutils "github.com/cloudwego/eino/utils/callbacks"
	arkModel "github.com/volcengine/volcengine-go-sdk/service/arkruntime/model"
)

// NewChatModel 根据环境变量配置创建并返回一个支持工具调用的聊天模型。
//
// 功能说明：
// 根据 MODEL_TYPE 环境变量选择模型提供商：
// 1. MODEL_TYPE == "ark"：创建火山引擎方舟（Ark）模型，并关闭思考模式
// 2. 其他值（默认）：创建 OpenAI（或 Azure OpenAI）兼容模型
//
// 参数：
//   - 无（配置全部来自环境变量）
//
// 返回值：
//   - model.ToolCallingChatModel: 支持工具调用的聊天模型接口
//
// 注意：模型初始化失败时直接调用 log.Fatalf 终止程序。
func NewChatModel() model.ToolCallingChatModel {
	// 读取模型类型环境变量并转换为小写
	modelType := strings.ToLower(os.Getenv("MODEL_TYPE"))

	// 当 MODEL_TYPE 为 "ark" 时，创建火山引擎方舟模型
	if modelType == "ark" {
		// 创建 Ark ChatModel
		cm, err := ark.NewChatModel(context.Background(), &ark.ChatModelConfig{
			// 从环境变量读取 Ark 相关配置
			APIKey:  os.Getenv("ARK_API_KEY"),  // Ark API 密钥
			Model:   os.Getenv("ARK_MODEL"),    // Ark 模型名称
			BaseURL: os.Getenv("ARK_BASE_URL"), // Ark API 基础 URL
			// 显式禁用思考模式（Thinking），适用于需要直接回答的场景
			Thinking: &arkModel.Thinking{
				Type: arkModel.ThinkingTypeDisabled,
			},
		})
		if err != nil {
			// 初始化失败时终止程序
			log.Fatalf("ark.NewChatModel failed: %v", err)
		}
		return cm
	}

	// 默认创建 OpenAI 兼容模型（也支持 Azure OpenAI）
	cm, err := openai.NewChatModel(context.Background(), &openai.ChatModelConfig{
		APIKey:  os.Getenv("OPENAI_API_KEY"),  // API 密钥
		Model:   os.Getenv("OPENAI_MODEL"),    // 模型名称
		BaseURL: os.Getenv("OPENAI_BASE_URL"), // API 基础 URL
		// 判断是否使用 Azure OpenAI 服务
		ByAzure: func() bool {
			// 当 OPENAI_BY_AZURE 为 "true" 时返回 true
			return os.Getenv("OPENAI_BY_AZURE") == "true"
		}(),
	})
	if err != nil {
		// 初始化失败时终止程序
		log.Fatalf("openai.NewChatModel failed: %v", err)
	}
	return cm
}

// GetInputLoggerCallback 返回一个聊天模型输入日志回调处理器。
//
// 功能说明：
// 创建一个回调处理器，在每次调用聊天模型前打印输入信息，
// 用于调试和分析代理传给模型的具体输入内容：
// 1. 打印代理名称
// 2. 打印每条消息的角色和内容
// 3. 如果消息包含工具调用，打印工具名称和参数
//
// 参数：
//   - 无
//
// 返回值：
//   - callbacks.Handler: 可供 callbacks.AppendGlobalHandlers 注册的回调处理器
func GetInputLoggerCallback() callbacks.Handler {
	// 创建回调处理器辅助器，并注册 ChatModel 的 OnStart 回调
	return cbutils.NewHandlerHelper().ChatModel(&cbutils.ModelCallbackHandler{
		// 模型调用开始时触发
		OnStart: func(ctx context.Context, info *callbacks.RunInfo, input *model.CallbackInput) context.Context {
			// 等待 20 秒（用于确保异步任务准备就绪，便于观察日志输出顺序）
			time.Sleep(20 * time.Second)
			// 打印输入信息的头部
			fmt.Printf("\n========================================\n")
			fmt.Printf("[ChatModel Input] Agent: %s\n", info.Name)
			fmt.Printf("========================================\n")
			// 遍历打印每条输入消息
			for i, msg := range input.Messages {
				fmt.Printf("  Message %d [%s]: %s\n", i+1, msg.Role, msg.Content)
				// 如果消息包含工具调用，打印每个工具的名称和参数
				if len(msg.ToolCalls) > 0 {
					fmt.Printf("    Tool Calls: %d\n", len(msg.ToolCalls))
					for j, tc := range msg.ToolCalls {
						fmt.Printf("      %d. %s: %s\n", j+1, tc.Function.Name, tc.Function.Arguments)
					}
				}
			}
			// 打印输入信息的尾部
			fmt.Printf("========================================\n\n")
			return ctx
		},
	}).Handler()
}
