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

// 本示例演示了如何在 ToolsNode 上配置 errorremover 中间件，
// 用于捕获本地工具调用过程中的错误，并返回自定义的错误信息。
//
// 关键要点：
//   - 中间件的顺序很重要：errorremover.Middleware() 必须放在
//     ToolCallMiddlewares 切片的最前面，才能捕获后续中间件或工具的错误
//
// Run: go run ./components/tool/middlewares/errorremover/example

package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/components/tool/middlewares/errorremover"
)

// WebSearch 是 web_search 工具的输入参数结构体。
// 通过 JSON tag 定义参数名，与工具调用的 Arguments 对应。
type WebSearch struct {
	URL string `json:"url"`
}

func main() {
	ctx := context.Background()

	// 创建一个模拟的 "web_search" 工具
	// 该工具设计为总是返回错误，以演示中间件的功能
	searcher, _ := utils.InferTool("web_search", "search content for web url", func(ctx context.Context, in *WebSearch) (string, error) {
		// 工具调用总是失败
		return "", fmt.Errorf("not found web url")
	})

	// 创建 ToolNode 并注入 errorremover 中间件
	// 该中间件会拦截工具执行的错误并将错误转换为正常响应
	tn, _ := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools:               []tool.BaseTool{searcher},
		ToolCallMiddlewares: []compose.ToolMiddleware{errorremover.Middleware()},
	})

	// 构造工具调用消息（模拟模型请求调用 web_search 工具）
	msg := schema.AssistantMessage("", []schema.ToolCall{
		{
			ID: "1",
			Function: schema.FunctionCall{
				Name:      "web_search",
				Arguments: `{"url":"web_url"}`,
			},
		},
	})

	// 模拟工具调用
	// 尽管底层 web_search 工具会失败，但 Invoke 调用会成功，
	// 因为中间件捕获错误并用注册的错误处理器结果替换了输出
	outs, err := tn.Invoke(ctx, msg)
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	// 打印结果
	// 输出内容是错误处理器返回的字符串，而非原始错误信息
	for _, o := range outs {
		fmt.Println("tool:", o.ToolName, "id:", o.ToolCallID, "content:", o.Content)
	}
}
