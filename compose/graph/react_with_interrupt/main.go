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

// 本文件演示 eino Graph 的"中断恢复"（Human-in-the-loop）功能
// （graph/react_with_interrupt 示例）。
//
// 场景：机票预订助手
//  1. 用户请求预订机票
//  2. 模型调用 BookTicket 工具
//  3. 在工具执行【之前】触发中断（WithInterruptBeforeNodes）
//  4. 人工检查工具的调用参数，可以修改后批准执行
//  5. 恢复执行，工具真正执行，最终返回结果
//
// 执行流程：
//
//	START → ChatTemplate → ChatModel → Branch(是否调用工具?)
//	                                          │ 是 → ToolsNode（执行前中断，等待人工确认）→ ChatModel（循环）
//	                                          │ 否 → END
//
// 中断/恢复机制的核心 API：
//   - compose.WithInterruptBeforeNodes：在指定节点执行前触发中断
//   - compose.WithCheckPointStore：设置 checkpoint 存储（保存中断状态）
//   - compose.ExtractInterruptInfo：从错误中提取中断信息（含 State）
//   - compose.WithStateModifier：恢复时通过修改器注入新的 State（如人工修改后的历史）
//   - compose.WithCheckPointID：指定 checkpoint ID，用于识别恢复的流程
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"
)

// main 演示 Graph 的中断恢复机制。
// 在循环中调用 Graph，如果遇到中断错误则处理中断并再次恢复执行。
func main() {
	// ========== 初始化 CozeLoop 链路追踪 ==========
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")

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

	// 注册 myState 类型的序列化名称（中断/恢复需要序列化）
	err := compose.RegisterSerializableType[myState]("state")
	if err != nil {
		log.Fatalf("RegisterSerializableType failed: %v", err)
	}

	// ========== 编译 Graph ==========
	// 泛型参数 [map[string]any, *schema.Message]：输入模板参数，输出最终消息
	runner, err := composeGraph[map[string]any, *schema.Message](
		ctx,
		newChatTemplate(ctx),    // 提示词模板
		newChatModel(ctx),       // 支持工具调用的聊天模型
		newToolsNode(ctx),       // 工具节点
		newCheckPointStore(ctx), // checkpoint 存储
	)
	if err != nil {
		log.Fatal(err)
	}

	var history []*schema.Message // 整个对话历史（含助手回复）

	// ========== 主循环：调用 → 处理中断 → 恢复 ==========
	for {
		// 调用 Graph：
		//   - WithCheckPointID("1")：指定 checkpoint ID，标识这次运行
		//   - WithStateModifier：恢复时执行的 State 修改器，
		//     将外部保存的 history 注入到 State 中（实现跨轮次记忆）
		result, err := runner.Invoke(ctx, map[string]any{"name": "Megumin", "location": "Beijing"}, compose.WithCheckPointID("1"), compose.WithStateModifier(func(ctx context.Context, path compose.NodePath, state any) error {
			state.(*myState).history = history
			return nil
		}))
		if err == nil {
			// 执行完成，没有中断，输出最终结果
			fmt.Printf("final result: %s", result.Content)
			break
		}

		// 遇到错误，检查是否为中断错误
		info, ok := compose.ExtractInterruptInfo(err)
		if !ok {
			log.Fatal(err) // 不是中断错误，直接退出
		}

		// ========== 处理中断 ==========
		// 从中断信息中恢复对话历史
		history = info.State.(*myState).history
		for i, tc := range history[len(history)-1].ToolCalls {
			fmt.Printf("will call tool: %s, arguments: %s\n", tc.Function.Name, tc.Function.Arguments)
			fmt.Print("Are the arguments as expected? (y/n): ")
			var response string
			_, _ = fmt.Scanln(&response)

			if strings.ToLower(response) == "n" {
				// 人工修改工具调用参数
				fmt.Print("Please enter the modified arguments: ")
				scanner := bufio.NewScanner(os.Stdin)
				var newArguments string
				if scanner.Scan() {
					newArguments = scanner.Text()
				}

				// 更新工具调用的参数
				history[len(history)-1].ToolCalls[i].Function.Arguments = newArguments
				fmt.Printf("Updated arguments to: %s\n", newArguments)
			}
		}
		// 修改后的 history 会通过 WithStateModifier 注入到 State，
		// 下一轮 Invoke 将从中断点恢复执行
	}
}

// newChatTemplate 创建提示词模板。
// 指导助手在用户请求订票时立即调用 BookTicket 工具。
func newChatTemplate(_ context.Context) prompt.ChatTemplate {
	return prompt.FromMessages(schema.FString,
		schema.SystemMessage("You are a helpful assistant. When the user asks to book a ticket, you MUST call the \"BookTicket\" tool immediately. Use the user's name as passenger_name, the destination as location, and \"000-0000-0000\" as passenger_phone_number if not provided."),
		schema.UserMessage("I'm {name}. Help me book a ticket to {location}"),
	)
}

// newChatModel 创建支持工具调用的聊天模型。
// 绑定 BookTicket 工具，使模型能够调用它。
func newChatModel(ctx context.Context) model.ToolCallingChatModel {
	cm, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:  os.Getenv("OPENAI_API_KEY"),
		Model:   os.Getenv("OPENAI_MODEL_NAME"),
		BaseURL: os.Getenv("OPENAI_BASE_URL"),
	})
	if err != nil {
		log.Fatal(err)
	}

	tools := getTools()
	var toolsInfo []*schema.ToolInfo
	for _, t := range tools {
		info, err := t.Info(ctx)
		if err != nil {
			log.Fatal(err)
		}
		toolsInfo = append(toolsInfo, info)
	}

	// 将工具绑定到聊天模型
	cmWithTools, err := cm.WithTools(toolsInfo)
	if err != nil {
		log.Fatal(err)
	}
	return cmWithTools
}

// bookInput 是 BookTicket 工具的输入结构体
type bookInput struct {
	Location             string `json:"location"`                         // 目的地
	PassengerName        string `json:"passenger_name"`                   // 乘客姓名
	PassengerPhoneNumber string `json:"passenger_phone_number,omitempty"` // 乘客电话（可选）
}

// newToolsNode 创建工具节点，用于执行 BookTicket 工具。
func newToolsNode(ctx context.Context) *compose.ToolsNode {
	tools := getTools()

	tn, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{Tools: tools})
	if err != nil {
		log.Fatal(err)
	}
	return tn
}

// newCheckPointStore 创建内存 checkpoint 存储。
// 生产中应使用 Redis、数据库等持久化存储。
func newCheckPointStore(ctx context.Context) compose.CheckPointStore {
	return &myStore{buf: make(map[string][]byte)}
}

// myState 是 Graph 的局部状态，保存整个对话历史
type myState struct {
	history []*schema.Message // 对话历史消息列表
}

// composeGraph 构建并编译中断恢复演示的 Graph。
//
// 参数：
//   - ctx：上下文
//   - tpl：提示词模板
//   - cm：支持工具调用的聊天模型
//   - tn：工具节点
//   - store：checkpoint 存储
//
// 泛型参数：
//   - I：Graph 输入类型
//   - O：Graph 输出类型
//
// 返回：编译好的 Runnable 和可能的错误
func composeGraph[I, O any](ctx context.Context, tpl prompt.ChatTemplate, cm model.ToolCallingChatModel, tn *compose.ToolsNode, store compose.CheckPointStore) (compose.Runnable[I, O], error) {
	// 创建 Graph，注册 State 生成函数
	g := compose.NewGraph[I, O](compose.WithGenLocalState(func(ctx context.Context) *myState {
		return &myState{}
	}))

	// 添加提示词模板节点
	err := g.AddChatTemplateNode(
		"ChatTemplate",
		tpl,
	)
	if err != nil {
		return nil, err
	}

	// 添加聊天模型节点，注册 State 前/后处理：
	//   - StatePreHandler：查询前，将输入消息追加到历史
	//   - StatePostHandler：查询后，将模型输出追加到历史
	err = g.AddChatModelNode(
		"ChatModel",
		cm,
		compose.WithStatePreHandler(func(ctx context.Context, in []*schema.Message, state *myState) ([]*schema.Message, error) {
			state.history = append(state.history, in...)
			return state.history, nil
		}),
		compose.WithStatePostHandler(func(ctx context.Context, out *schema.Message, state *myState) (*schema.Message, error) {
			state.history = append(state.history, out)
			return out, nil
		}),
	)
	if err != nil {
		return nil, err
	}

	// 添加工具节点
	// StatePreHandler：在工具执行前，从历史中取出最后一个消息（包含 ToolCalls）
	err = g.AddToolsNode("ToolsNode", tn, compose.WithStatePreHandler(func(ctx context.Context, in *schema.Message, state *myState) (*schema.Message, error) {
		return state.history[len(state.history)-1], nil
	}))
	if err != nil {
		return nil, err
	}

	// ========== 连接节点 ==========
	// 入口 → 模板 → 模型 → 分支
	err = g.AddEdge(compose.START, "ChatTemplate")
	if err != nil {
		return nil, err
	}
	err = g.AddEdge("ChatTemplate", "ChatModel")
	if err != nil {
		return nil, err
	}
	// 工具执行完成后回到模型（构成 ReAct 循环）
	err = g.AddEdge("ToolsNode", "ChatModel")
	if err != nil {
		return nil, err
	}
	// 分支：根据模型是否调用工具决定走工具还是结束
	err = g.AddBranch("ChatModel", compose.NewGraphBranch(func(ctx context.Context, in *schema.Message) (endNode string, err error) {
		if len(in.ToolCalls) > 0 {
			return "ToolsNode", nil // 有工具调用 → 执行工具
		}
		return compose.END, nil // 无工具调用 → 输出最终结果
	}, map[string]bool{"ToolsNode": true, compose.END: true}))
	if err != nil {
		return nil, err
	}

	// ========== 编译 Graph ==========
	return g.Compile(
		ctx,
		// 使用 checkpoint 存储保存中断状态
		compose.WithCheckPointStore(store),
		// 在 ToolsNode 执行【之前】触发中断，让用户确认工具参数
		compose.WithInterruptBeforeNodes([]string{"ToolsNode"}),
	)
}

// getTools 返回所有可用工具列表。
// 本例只有一个 BookTicket 工具：预订指定地点的车票。
func getTools() []tool.BaseTool {
	getWeather, err := utils.InferTool("BookTicket", "this tool can book ticket of the specific location", func(ctx context.Context, input bookInput) (output string, err error) {
		return "success", nil
	})
	if err != nil {
		log.Fatal(err)
	}

	return []tool.BaseTool{
		getWeather,
	}
}

// myStore 是简单的内存 checkpoint 存储实现。
// 实现 compose.CheckPointStore 接口。
type myStore struct {
	buf map[string][]byte // checkpoint ID → 序列化数据
}

// Get 根据 checkpoint ID 获取存储的数据。
func (m *myStore) Get(ctx context.Context, checkPointID string) ([]byte, bool, error) {
	data, ok := m.buf[checkPointID]
	return data, ok, nil
}

// Set 根据 checkpoint ID 存储数据。
func (m *myStore) Set(ctx context.Context, checkPointID string, checkPoint []byte) error {
	m.buf[checkPointID] = checkPoint
	return nil
}
