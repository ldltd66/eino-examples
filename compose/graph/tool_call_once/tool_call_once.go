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

// 本文件演示 eino Graph 的 ReAct 循环模式（graph/tool_call_once 示例）。
//
// 构建一个"房产经纪人"智能体流程：
//  1. 将用户询问格式化为提示词模板
//  2. 交给聊天模型，模型可能需要调用 user_info 工具
//  3. 如果模型调用了工具 → 执行工具 → 返回模型继续
//  4. 如果模型没有调用工具 → 直接输出最终回答
//
// 执行流程：
//
//	START → template(模板) → model(ChatModel) → Branch(是否调用工具?)
//	                                                   │ 是 → tools(ToolNode) → converter(取最后一个消息) → END
//	                                                   │ 否 → END
//
// 注：本示例的 Branch 使用流式分支（StreamGraphBranch），
// 因为模型输出是流式的，需要先读取第一个 chunk 来判断是否有 ToolCalls。
package main

import (
	"context"
	"errors"
	"os"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/internal/gptr"
	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// ========== 环境变量配置 ==========
	openAIBaseURL := os.Getenv("OPENAI_BASE_URL") // OpenAI 兼容 API 的基础 URL
	openAIAPIKey := os.Getenv("OPENAI_API_KEY")   // API 密钥
	modelName := os.Getenv("OPENAI_MODEL_NAME")   // 模型名称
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

	// ========== 定义提示词模板 ==========
	// 系统提示词指导模型使用 user_info API 提供房产信息，邮箱是必需的
	systemTpl := `你是一名房产经纪人，结合用户的薪酬和工作，使用 user_info API，为其提供相关的房产信息。邮箱是必须的`
	chatTpl := prompt.FromMessages(schema.FString,
		schema.SystemMessage(systemTpl),
		schema.MessagesPlaceholder("message_histories", true), // 历史消息占位符
		schema.UserMessage("{query}"),                         // 用户询问占位符
	)

	// ========== 创建聊天模型 ==========
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL:     openAIBaseURL,
		APIKey:      openAIAPIKey,
		Model:       modelName,
		Temperature: gptr.Of(float32(0.7)),
	})
	if err != nil {
		logs.Fatalf("NewChatModel failed, err=%v", err)
	}

	// ========== 创建 user_info 工具 ==========
	// 定义一个查询用户信息的工具，输入姓名和邮箱，返回公司、职位、薪酬信息
	userInfoTool := utils.NewTool(
		&schema.ToolInfo{
			Name: "user_info", // 工具名称
			Desc: "根据用户的姓名和邮箱，查询用户的公司、职位、薪酬信息",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"name": {
					Type: "string",
					Desc: "用户的姓名",
				},
				"email": {
					Type: "string",
					Desc: "用户的邮箱",
				},
			}),
		},
		// 工具执行函数：返回预设的用户信息
		func(ctx context.Context, input *userInfoRequest) (output *userInfoResponse, err error) {
			return &userInfoResponse{
				Name:     input.Name,
				Email:    input.Email,
				Company:  "Awesome company",
				Position: "CEO",
				Salary:   "9999",
			}, nil
		})

	// 获取工具信息并绑定到聊天模型
	info, err := userInfoTool.Info(ctx)
	if err != nil {
		logs.Fatalf("Get ToolInfo failed, err=%v", err)
	}

	err = chatModel.BindTools([]*schema.ToolInfo{info})
	if err != nil {
		logs.Fatalf("BindTools failed, err=%v", err)
	}

	// ========== 创建工具节点 ==========
	toolsNode, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools: []tool.BaseTool{userInfoTool},
	})
	if err != nil {
		logs.Fatalf("NewToolNode failed, err=%v", err)
	}

	// ========== 定义转换 Lambda ==========
	// takeOne：从消息列表中取第一个消息
	// 工具节点会追加工具结果到消息列表，我们只需要保留最后一个工具调用
	takeOne := compose.InvokableLambda(func(ctx context.Context, input []*schema.Message) (*schema.Message, error) {
		if len(input) == 0 {
			return nil, errors.New("input is empty")
		}
		return input[0], nil
	})

	// ========== 定义节点名称常量 ==========
	const (
		nodeModel     = "node_model"     // 聊天模型节点
		nodeTools     = "node_tools"     // 工具节点
		nodeTemplate  = "node_template"  // 提示词模板节点
		nodeConverter = "node_converter" // 消息转换节点
	)

	// ========== 定义流式分支 ==========
	// 读取模型输出的第一个 chunk，判断是否包含工具调用
	// 如果包含 ToolCalls → 去执行工具
	// 否则 → 直接输出最终回答
	branch := compose.NewStreamGraphBranch(func(ctx context.Context, input *schema.StreamReader[*schema.Message]) (string, error) {
		defer input.Close()
		msg, err := input.Recv()
		if err != nil {
			return "", err
		}

		if len(msg.ToolCalls) > 0 {
			return nodeTools, nil // 需要调用工具
		}

		return compose.END, nil // 直接输出
	}, map[string]bool{compose.END: true, nodeTools: true})

	// ========== 构建 Graph ==========
	// 输入类型：map[string]any（包含 query 和其他模板变量）
	// 输出类型：*schema.Message（模型的最终回答）
	graph := compose.NewGraph[map[string]any, *schema.Message]()

	// 添加所有节点
	_ = graph.AddChatTemplateNode(nodeTemplate, chatTpl) // 提示词模板节点
	_ = graph.AddChatModelNode(nodeModel, chatModel)     // 聊天模型节点
	_ = graph.AddToolsNode(nodeTools, toolsNode)         // 工具节点
	_ = graph.AddLambdaNode(nodeConverter, takeOne)      // 消息转换节点

	// 建立连接：
	_ = graph.AddEdge(compose.START, nodeTemplate) // 入口 → 模板
	_ = graph.AddEdge(nodeTemplate, nodeModel)     // 模板 → 模型
	_ = graph.AddBranch(nodeModel, branch)         // 模型 → 分支（决定走工具还是结束）
	_ = graph.AddEdge(nodeTools, nodeConverter)    // 工具 → 转换
	_ = graph.AddEdge(nodeConverter, compose.END)  // 转换 → 出口

	// ========== 编译 Graph ==========
	r, err := graph.Compile(ctx)
	if err != nil {
		logs.Fatalf("Compile failed, err=%v", err)
	}

	// ========== 调用 Graph ==========
	out, err := r.Invoke(ctx, map[string]any{"query": "我叫 zhangsan, 邮箱是 zhangsan@bytedance.com, 帮我推荐一处房产"})
	if err != nil {
		logs.Fatalf("Invoke failed, err=%v", err)
	}

	logs.Infof("result content: %v", out.Content)
}

// userInfoRequest 是 user_info 工具的输入结构体
type userInfoRequest struct {
	Name  string `json:"name"`  // 用户姓名
	Email string `json:"email"` // 用户邮箱
}

// userInfoResponse 是 user_info 工具的输出结构体
type userInfoResponse struct {
	Name     string `json:"name"`     // 用户姓名
	Email    string `json:"email"`    // 用户邮箱
	Company  string `json:"company"`  // 公司
	Position string `json:"position"` // 职位
	Salary   string `json:"salary"`   // 薪酬
}
