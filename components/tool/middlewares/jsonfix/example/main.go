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

// 本示例演示了如何在 ToolsNode 上配置 jsonfix 中间件，
// 用于在调用本地工具前修复 LLM 产生的无效 JSON 参数。
//
// 场景：LLM 生成了包含 LLM 标记和格式异常的 JSON 参数，
// jsonfix 中间件会在执行前自动修复这些格式问题。
//
// Run: go run ./components/tool/middlewares/jsonfix/example
package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	jsonfix "github.com/cloudwego/eino-examples/components/tool/middlewares/jsonfix"
)

// greetReq 是 greeter 工具的请求参数结构体。
type greetReq struct {
	Name string `json:"name"`
}

// greetResp 是 greeter 工具的响应结构体。
type greetResp struct {
	Greeting string `json:"greeting"`
}

func main() {
	ctx := context.Background()

	// 创建一个简单的本地工具 greeter
	// 使用 InferTool 自动推导参数和返回值类型
	greeter, _ := utils.InferTool("greeter", "greet by name", func(ctx context.Context, in *greetReq) (*greetResp, error) {
		return &greetResp{Greeting: "Hello, " + in.Name}, nil
	})

	// 创建 ToolNode 并注册 jsonfix 中间件
	// 中间件会在工具执行前自动修复 JSON 参数
	tn, _ := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools:               []tool.BaseTool{greeter},
		ToolCallMiddlewares: []compose.ToolMiddleware{jsonfix.Middleware()},
	})

	// 构造包含无效 JSON 参数的助手消息，模拟 LLM 的输出
	// 参数包含 LLM 标记 <|FunctionCallBegin|> 和未转义的引号
	msg := schema.AssistantMessage("", nil)
	msg.ToolCalls = []schema.ToolCall{{
		ID: "1",
		Function: schema.FunctionCall{
			Name:      "greeter",
			Arguments: "noise <|FunctionCallBegin|>{\"name\":\"Alice\"1\"\"}<|FunctionCallEnd|>",
		},
	}}

	// 调用 ToolNode，中间件会先修复 JSON 参数再执行工具
	outs, err := tn.Invoke(ctx, msg)
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	for _, o := range outs {
		fmt.Println("tool:", o.ToolName, "id:", o.ToolCallID, "content:", o.Content)
	}
}
