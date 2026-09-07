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

// 本示例演示了如何使用 CurlRT 进行同步调用的日志记录。
// 在 HTTP 请求发送前记录 cURL 风格的请求日志，在收到完整响应后记录响应日志。
//
// 运行前提：
//   - 设置环境变量：OPENAI_BASE_URL, OPENAI_API_KEY, OPENAI_MODEL
//   - 设置环境变量：OPENAI_BY_AZURE=true（如果使用 Azure OpenAI）
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/components/model/httptransport"
)

// ctxKey 是上下文键的自定义类型，避免与其他包的键冲突
type ctxKey string

// logIDKey 是日志追踪的上下文键，用于在请求上下文中存储请求 ID
const logIDKey ctxKey = "log_id"

func main() {
	ctx := context.Background()

	// 创建带有 CurlRT 的 HTTP 客户端（不启用流式日志）
	// 与 stream 示例相比，这里没有启用 WithStreamLogging
	client := &http.Client{Transport: httptransport.NewCurlRT(
		http.DefaultTransport,
		httptransport.WithLogger(log.Default()),
		httptransport.WithCtxLogger(httptransport.IDCtxLogger{L: log.Default()}),
		httptransport.WithPrintAuth(false),
		httptransport.WithMaskHeaders([]string{"X-API-KEY", "API-KEY"}),
	)}

	// 创建 OpenAI 聊天模型，使用带有日志功能的 HTTP 客户端
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL:    os.Getenv("OPENAI_BASE_URL"),
		APIKey:     os.Getenv("OPENAI_API_KEY"),
		Model:      os.Getenv("OPENAI_MODEL"),
		ByAzure:    os.Getenv("OPENAI_BY_AZURE") == "true",
		HTTPClient: client, // 注入带有日志功能的 HTTP 客户端
	})
	if err != nil {
		log.Fatal(err)
	}

	// 构造输入消息
	input := []*schema.Message{
		schema.SystemMessage("You are a helpful assistant."),
		schema.UserMessage("Say hello in one sentence."),
	}

	// 在上下文中设置请求 ID，用于日志追踪
	ctx = context.WithValue(ctx, logIDKey, "invoke-req-001")

	// 调用同步接口 - CurlRT 会记录请求和响应的完整日志
	msg, err := chatModel.Generate(ctx, input)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(msg.Content)
}
