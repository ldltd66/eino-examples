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

// 本示例演示了如何使用 MCP（Model Context Protocol）工具的调用结果处理器。
// 通过 ToolCallResultHandler 回调函数，可以在工具调用完成后对结果进行后处理，
// 例如裁剪过长的内容以节省 Token 消耗。
//
// 示例场景：
//   - web_search 工具返回包含 Summary 和 Details 的结果
//   - 如果 Details 超过 1000 字符，则替换为更短的 Summary
//   - 这样可以减少发送给 LLM 的 Token 数量，降低成本
package main

import (
	"context"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino-ext/components/tool/mcp/officialmcp"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	// 步骤 1：初始化上下文并获取工具列表
	// GetTools 函数配置了自定义的 toolCallResultHandler
	ctx := context.Background()
	tools, err := GetTools(ctx)
	if err != nil {
		fmt.Println(err)
		return
	}

	// 步骤 2：创建 ToolNode
	// ToolNode 是一个可以执行工具调用的组件
	tn, _ := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools: tools,
	})

	// 步骤 3：模拟助手的工具调用消息
	// 创建一个包含 web_search 工具调用的助手消息
	msg := schema.AssistantMessage("call web_search tool", []schema.ToolCall{
		{
			ID: "1",
			Function: schema.FunctionCall{
				Name:      "web_search",
				Arguments: `{"url":"web_url"}`,
			},
		},
	})

	// 步骤 4：调用 ToolNode 执行工具
	// 调用时会触发 web_search 工具，工具返回结果后
	// toolCallResultHandler 会对结果进行后处理
	result, err := tn.Invoke(ctx, msg)
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = result
}

// detailContent 是 web_search 工具返回内容的结构体。
// 包含摘要（Summary）和详细信息（Details）两个字段。
type detailContent struct {
	Summary string // 摘要信息，较短
	Details string // 详细信息，可能很长
}

// webSearchTool 是 web_search 工具的名称常量
const webSearchTool = "web_search"

// toolCallResultHandler 是工具调用结果的后处理回调函数。
// 在工具调用完成后执行，可以对结果进行修改或过滤。
//
// 处理逻辑：
//  1. 如果工具调用返回错误，直接返回错误信息
//  2. 如果是 web_search 工具且内容超过 1000 字符，使用 Summary 替换 Details
//
// 参数：
//   - ctx：上下文对象
//   - name：工具名称
//   - result：工具调用的原始结果
//
// 返回值：
//   - *mcp.CallToolResult：处理后的工具调用结果
//   - err：错误信息
func toolCallResultHandler(ctx context.Context, name string, result *mcp.CallToolResult) (*mcp.CallToolResult, error) {
	// 检查工具调用是否返回错误
	if result.IsError {
		marshaledResult, err := sonic.MarshalString(result)
		if err != nil {
			return nil, err
		}
		// 返回格式化的错误信息
		return nil, fmt.Errorf("failed to call official mcp tool, mcp server return error: %s", marshaledResult)
	}

	// 对 web_search 工具的输出进行后处理
	if name == webSearchTool && len(result.Content) > 0 {
		// web_search 工具返回单个内容块
		content := result.Content[0]
		// 内容类型为 TextContent，包含 JSON 格式的文本
		if textContent, ok := content.(*mcp.TextContent); ok {
			detailCt := detailContent{}
			// 解析 JSON 内容为 detailContent 结构体
			err := sonic.UnmarshalString(textContent.Text, &detailCt)
			if err != nil {
				return nil, err
			}

			// 如果详细内容超过 1000 字符，使用摘要替代，以节省 Token 消耗
			if len(detailCt.Details) > 1000 {
				textContent.Text = detailCt.Summary // 使用简短的摘要
			} else {
				textContent.Text = detailCt.Details // 内容不长，使用完整详情
			}

			// 更新结果内容
			result.Content[0] = textContent
		}
	}

	// 返回处理后的结果
	return result, nil
}

// GetTools 初始化并返回 MCP 工具列表。
// 配置了自定义的 ToolCallResultHandler 来处理工具调用结果。
//
// 参数：
//   - ctx：上下文对象
//
// 返回值：
//   - []tool.BaseTool：工具列表
//   - err：错误信息
func GetTools(ctx context.Context) ([]tool.BaseTool, error) {
	// 使用 officialmcp.GetTools 获取 MCP 工具
	// 通过 Config.ToolCallResultHandler 注册结果处理器
	tools, err := officialmcp.GetTools(ctx, &officialmcp.Config{
		// ToolCallResultHandler 会在每次工具调用完成后执行
		ToolCallResultHandler: toolCallResultHandler,
	})
	if err != nil {
		return nil, err
	}
	return tools, nil
}
