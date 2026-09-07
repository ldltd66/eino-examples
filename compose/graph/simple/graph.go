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

// 本文件演示 eino Graph 的基本用法（graph/simple 示例）。
//
// 构建一个简单的聊天机器人图：
//   - prompt 节点：将用户输入格式化为 Chat 模板
//   - model 节点：调用聊天模型生成回复
//   - 支持 Invoke 和 Stream 两种调用方式
//
// 执行流程：
//
//	START → prompt(模板) → model(mockChatModel) → END
//
// 本示例使用 TailchatModel 模拟真实的聊天模型，包含：
//   - Generate：一次性生成完整回复
//   - Stream：流式生成回复，逐段输出
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/devops/visualize"
)

// 定义节点名称常量，便于引用和避免拼写错误
const (
	nodeOfModel  = "model"  // 聊天模型节点
	nodeOfPrompt = "prompt" // 提示词模板节点
)

func main() {
	// ========== 初始化 CozeLoop 链路追踪 ==========
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID") // CozeLoop 链路追踪配置

	ctx := context.Background()
	var handlers []callbacks.Handler
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			panic(err)
		}
		defer client.Close(ctx)
		handlers = append(handlers, clc.NewLoopHandler(client))
	}
	callbacks.AppendGlobalHandlers(handlers...)

	// ========== 创建 Graph ==========
	// 输入类型：map[string]any（包含 position 等占位符变量）
	// 输出类型：*schema.Message（模型生成的完整回复）
	g := compose.NewGraph[map[string]any, *schema.Message]()

	// ========== 定义 ChatTemplate 提示词模板 ==========
	// 使用 FString 格式化模板，{location} 是占位符
	// 输入 map 中的 location 字段会被替换到模板中
	pt := prompt.FromMessages(
		schema.FString,
		schema.UserMessage("what's the weather in {location}?"),
	)

	// ========== 添加节点 ==========
	// 添加提示词模板节点（错误检查可以省略，因为 Compile 时会统一检查）
	_ = g.AddChatTemplateNode(nodeOfPrompt, pt)
	// 添加聊天模型节点，使用 mockChatModel（模拟实现，不依赖真实 API）
	_ = g.AddChatModelNode(nodeOfModel, &mockChatModel{}, compose.WithNodeName("ChatModel"))

	// ========== 连接节点 ==========
	// 建立有向边：START → prompt → model → END
	_ = g.AddEdge(compose.START, nodeOfPrompt)
	_ = g.AddEdge(nodeOfPrompt, nodeOfModel)
	_ = g.AddEdge(nodeOfModel, compose.END)

	// ========== 编译 Graph ==========
	// 编译选项：
	//   - WithMaxRunSteps(10)：限制最大执行步骤数，防止死循环
	//   - WithGraphCompileCallbacks：注册编译期回调，生成 Mermaid 图
	//   - WithGraphName("SimpleGraph")：设置 Graph 名称，用于调试
	gen := visualize.NewMermaidGenerator("compose/graph/simple")
	r, err := g.Compile(ctx,
		compose.WithMaxRunSteps(10),
		compose.WithGraphCompileCallbacks(gen),
		compose.WithGraphName("SimpleGraph"),
	)
	if err != nil {
		panic(err)
	}

	// Mermaid markdown 和图片会自动生成到 compose/graph/simple 目录

	// ========== Invoke 调用：一次性获取完整结果 ==========
	in := map[string]any{"location": "beijing"}
	ret, err := r.Invoke(ctx, in)
	if err != nil {
		panic(err)
	}
	fmt.Println("invoke result: ", ret)

	// ========== Stream 调用：逐段获取流式结果 ==========
	s, err := r.Stream(ctx, in)
	if err != nil {
		panic(err)
	}

	defer s.Close()
	for {
		chunk, err := s.Recv()
		if err != nil {
			if err == io.EOF {
				break
			}
			panic(err)
		}

		fmt.Println("stream chunk: ", chunk)
	}
}

// mockChatModel 是一个模拟的聊天模型，实现了 model.ChatModel 接口。
// 它不依赖真实的 OpenAI API，而是返回预设的回复内容。
type mockChatModel struct{}

// Generate 实现一次性生成完整回复的接口。
//
// 参数：
//   - ctx：上下文
//   - input：输入的消息列表
//   - opts：模型选项
//
// 返回：一个固定的助手消息 "the weather is good"
func (m *mockChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return schema.AssistantMessage("the weather is good", nil), nil
}

// Stream 实现流式生成回复的接口。
// 将回复 "the weather is good" 分成两个 chunk 发送：("the weather is", " good")。
//
// 参数：
//   - ctx：上下文
//   - input：输入的消息列表
//   - opts：模型选项
//
// 返回：一个流式读取器，通过 Recv() 逐段读取生成的内容
func (m *mockChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	// 创建管道：写端 goroutine 发送数据，读端返回给调用方
	sr, sw := schema.Pipe[*schema.Message](0)
	go func() {
		defer sw.Close()
		sw.Send(schema.AssistantMessage("the weather is", nil), nil)
		sw.Send(schema.AssistantMessage(" good", nil), nil)
	}()
	return sr, nil
}

// BindTools 绑定工具（本示例中未使用工具，直接 panic 表示未实现）。
func (m *mockChatModel) BindTools(tools []*schema.ToolInfo) error {
	panic("implement me")
}
