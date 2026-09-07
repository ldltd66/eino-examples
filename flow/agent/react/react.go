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

// Package main 实现了 ReAct (Reasoning + Acting) Agent 的示例程序。
// ReAct 模式是一种经典的 Agent 架构，它让大模型交替进行"思考"和"行动"：
// 1. 大模型分析用户输入，决定需要调用哪些工具
// 2. 工具执行后返回结果
// 3. 大模型根据工具结果继续推理，决定是继续调用工具还是给出最终答案
//
// 本示例演示了一个餐厅推荐助手的完整流程：
// - 使用 ARK 大模型作为底座模型
// - 配备餐厅查询和菜品查询两个工具
// - 通过流式输出展示 Agent 的推理过程
// - 集成 CozeLoop 进行链路追踪
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/devops/visualize"
	"github.com/cloudwego/eino-examples/flow/agent/react/tools"
	"github.com/cloudwego/eino-examples/internal/logs"
)

// main 函数是程序入口，完成以下工作：
// 1. 从环境变量读取配置（ARK API Key、模型名称、CozeLoop 追踪配置）
// 2. 初始化 CozeLoop 追踪回调（可选）
// 3. 创建 ARK 聊天模型
// 4. 准备工具（餐厅查询、菜品查询）
// 5. 创建 ReAct Agent
// 6. 以流式方式调用 Agent 并输出结果
func main() {
	arkApiKey := os.Getenv("ARK_API_KEY")
	arkModelName := os.Getenv("ARK_MODEL_NAME")
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID") // use cozeloop trace, from https://loop.coze.cn/open/docs/cozeloop/go-sdk#4a8c980e

	ctx := context.Background()
	var handlers []callbacks.Handler
	// 如果配置了 CozeLoop 追踪令牌和工作空间 ID，则创建追踪客户端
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

	// minimal: we will export graph via API when available and compile a mermaid diagram

	// Create a new cached ark chat model.
	// arkModel, err = NewCachedARKChatModel(ctx, config)

	// 配置 ARK 大模型：APIKey 用于身份认证，Model 指定使用的模型名称
	config := &ark.ChatModelConfig{
		APIKey: arkApiKey,
		Model:  arkModelName,
	}
	arkModel, err := ark.NewChatModel(ctx, config)
	if err != nil {
		logs.Errorf("failed to create chat model: %v", err)
		return
	}

	// prepare tools
	// 准备 Agent 可调用的工具：查询餐厅和查询菜品
	restaurantTool := tools.GetRestaurantTool()
	dishTool := tools.GetDishTool()

	// prepare persona (system prompt) (optional)
	// 定义 Agent 的"人设"（系统提示词），用于指导大模型的行为方式
	persona := `# Character:
你是一个帮助用户推荐餐厅和菜品的助手，根据用户的需要，查询餐厅信息并推荐，查询餐厅的菜品并推荐。
`

	// replace tool call checker with a custom one: check all trunks until you get a tool call
	// because some models(claude or doubao 1.5-pro 32k) do not return tool call in the first response
	// uncomment the following code to enable it
	/*toolCallChecker := func(ctx context.Context, sr *schema.StreamReader[*schema.Message]) (bool, error) {
		defer sr.Close()
		for {
			msg, err := sr.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					// finish
					break
				}

				return false, err
			}

			if len(msg.ToolCalls) > 0 {
				return true, nil
			}
		}
		return false, nil
	}*/

	// 创建 ReAct Agent，这是整个示例的核心：
	// - ToolCallingModel: 具备工具调用能力的大模型
	// - ToolsConfig: 配置 Agent 可用的工具列表
	// 注释中展示了如何自定义 StreamToolCallChecker 来处理部分模型
	// 首轮响应不返回工具调用的情况（如 claude 或 doubao 1.5-pro 32k）
	rAgent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: arkModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: []tool.BaseTool{restaurantTool, dishTool},
		},
		// StreamToolCallChecker: toolCallChecker, // uncomment it to replace the default tool call checker with custom one
	})
	if err != nil {
		logs.Errorf("failed to create agent: %v", err)
		return
	}

	// if you want ping/pong, use Generate
	// msg, err := agent.Generate(ctx, []*schema.Message{
	// 	{
	// 		Role:    schema.User,
	// 		Content: "我在北京，给我推荐一些菜，需要有口味辣一点的菜，至少推荐有 2 家餐厅",
	// 	},
	// }, react.WithCallbacks(&myCallback{}))
	// if err != nil {
	// 	log.Printf("failed to generate: %v\n", err)
	// 	return
	// }
	// fmt.Println(msg.String())

	// If you want to use ark caching in react, call ark.WithCache()
	//cacheOption := &ark.CacheOption{
	//	APIType: ark.ResponsesAPI,
	//	SessionCache: &ark.SessionCacheConfig{
	//		EnableCache: true,
	//		TTL:         3600,
	//	},
	//}

	// 配置 Agent 的调用选项：
	// 注入自定义回调 LoggerCallback，用于打印各节点的输入输出
	opt := []agent.AgentOption{
		agent.WithComposeOptions(compose.WithCallbacks(&LoggerCallback{})),
		// react.WithChatModelOptions(ark.WithCache(cacheOption)),
	}

	// Export graph and compile with mermaid (non-critical path)
	// 导出 Agent 内部图结构并生成 Mermaid 拓扑图（仅用于可视化，失败不影响主流程）
	{
		anyG, opts := rAgent.ExportGraph()
		gen := visualize.NewMermaidGenerator("flow/agent/react")
		g := compose.NewGraph[[]*schema.Message, *schema.Message]()
		_ = g.AddGraphNode("react_agent", anyG, opts...)
		_ = g.AddEdge(compose.START, "react_agent")
		_ = g.AddEdge("react_agent", compose.END)
		_, _ = g.Compile(context.Background(), compose.WithGraphCompileCallbacks(gen))
	}

	// 以流式方式调用 Agent：
	// 输入包含系统提示词（人设）和用户问题
	sr, err := rAgent.Stream(ctx, []*schema.Message{
		{
			Role:    schema.System,
			Content: persona,
		},
		{
			Role:    schema.User,
			Content: "我在北京，给我推荐一些菜，需要有口味辣一点的菜，至少推荐有 2 家餐厅",
		},
	}, opt...)
	if err != nil {
		logs.Errorf("failed to stream: %v", err)
		return
	}

	defer sr.Close() // remember to close the stream. 记得关闭流

	logs.Infof("\n\n===== start streaming =====\n\n")

	// 循环读取流式输出，直到遇到 EOF 表示输出结束
	for {
		msg, err := sr.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				// finish. 输出完毕
				break
			}
			// error. 发生错误
			logs.Infof("failed to recv: %v", err)
			return
		}

		// 打字机打印. 逐 token 输出大模型生成的内容，产生打字机效果
		logs.Tokenf("%v", msg.Content)
	}

	logs.Infof("\n\n===== finished =====\n")
	time.Sleep(2 * time.Second) // 等待日志/trace 上报后再退出
}

// LoggerCallback 是 ReAct Agent 的回调处理器，用于观测 Agent 运行过程中的每一步。
// 它通过嵌入 callbacks.HandlerBuilder 获得所有回调方法的默认实现，
// 只需要覆写关心的回调方法即可。
type LoggerCallback struct {
	callbacks.HandlerBuilder // 可以用 callbacks.HandlerBuilder 来辅助实现 callback
}

// OnStart 在节点开始执行时被调用，打印节点接收到的输入。
// 参数:
//   - ctx: 上下文
//   - info: 当前运行节点的信息（component、type、name 等）
//   - input: 节点的输入数据
//
// 返回值: 处理后的上下文
func (cb *LoggerCallback) OnStart(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
	fmt.Println("==================")
	inputStr, _ := json.MarshalIndent(input, "", "  ")
	fmt.Printf("[OnStart] %s\n", string(inputStr))
	return ctx
}

// OnEnd 在节点正常执行结束时被调用，打印节点的输出结果。
// 参数:
//   - ctx: 上下文
//   - info: 当前运行节点的信息
//   - output: 节点的输出数据
//
// 返回值: 处理后的上下文
func (cb *LoggerCallback) OnEnd(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
	fmt.Println("=========[OnEnd]=========")
	outputStr, _ := json.MarshalIndent(output, "", "  ")
	fmt.Println(string(outputStr))
	return ctx
}

// OnError 在节点执行出错时被调用，打印错误信息。
// 参数:
//   - ctx: 上下文
//   - info: 当前运行节点的信息
//   - err: 错误对象
//
// 返回值: 处理后的上下文
func (cb *LoggerCallback) OnError(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
	fmt.Println("=========[OnError]=========")
	fmt.Println(err)
	return ctx
}

// OnEndWithStreamOutput 在处理流式输出结束时被调用。
// 它启动一个 goroutine 异步消费输出流，只打印 graph 级别的输出，
// 避免每个流式节点都重复打印一遍。
// 参数:
//   - ctx: 上下文
//   - info: 当前运行节点的信息
//   - output: 流式输出的读取器
//
// 返回值: 处理后的上下文
func (cb *LoggerCallback) OnEndWithStreamOutput(ctx context.Context, info *callbacks.RunInfo,
	output *schema.StreamReader[callbacks.CallbackOutput],
) context.Context {
	graphInfoName := react.GraphName

	go func() {
		defer func() {
			if err := recover(); err != nil {
				fmt.Println("[OnEndStream] panic err:", err)
			}
		}()

		defer output.Close() // remember to close the stream in defer. 记得在 defer 中关闭流

		fmt.Println("=========[OnEndStream]=========")
		// 循环消费流式输出中的每一帧数据
		for {
			frame, err := output.Recv()
			if errors.Is(err, io.EOF) {
				// finish. 流输出完毕
				break
			}
			if err != nil {
				fmt.Printf("internal error: %s\n", err)
				return
			}

			s, err := json.Marshal(frame)
			if err != nil {
				fmt.Printf("internal error: %s\n", err)
				return
			}

			// 仅当当前节点是 graph 本身时才打印输出，否则每个 stream 节点的输出都会打印一遍
			if info.Name == graphInfoName {
				fmt.Printf("%s: %s\n", info.Name, string(s))
			}
		}
	}()
	return ctx
}

// OnStartWithStreamInput 在处理流式输入开始时被调用。
// 这里直接关闭输入流并返回，因为本示例不需要处理流式输入。
// 参数:
//   - ctx: 上下文
//   - info: 当前运行节点的信息
//   - input: 流式输入的读取器
//
// 返回值: 处理后的上下文
func (cb *LoggerCallback) OnStartWithStreamInput(ctx context.Context, info *callbacks.RunInfo,
	input *schema.StreamReader[callbacks.CallbackInput],
) context.Context {
	defer input.Close()
	return ctx
}
