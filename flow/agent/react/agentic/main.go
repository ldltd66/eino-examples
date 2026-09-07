/*
 * Copyright 2026 CloudWeGo Authors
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
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/bytedance/sonic"
	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/cloudwego/eino/utils/callbacks"
	"github.com/coze-dev/cozeloop-go"
	"github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses"
)

// main 是 agentic 示例的入口：构建一个"新闻助手" ReAct Agent 并执行一轮对话。
//
// 整体流程：
//  1. 连接 CozeLoop 观测平台（用于链路追踪）
//  2. 创建 agenticark 模型（火山方舟 Responses API 封装），并开启服务端工具 web_search
//  3. 传入本地工具（summarize_news / get_user_location），配置 summarize_news 为"命中即返回"
//  4. 用 react.go 中的 NewAgent 构建 ReAct 图
//  5. 以流式方式提问"最近三天有什么新闻"，模型会依次调用 web_search ->
//     get_user_location -> summarize_news（命中后直接返回结果）
//  6. 打印最终输出（格式化展示新闻摘要列表），并观察回调/CozeLoop 中间过程
func main() {
	ctx := context.Background()

	// 创建 CozeLoop 客户端（观测平台），需要环境变量 COZLOOP_API_TOKEN / COZLOOP_WORKSPACE_ID
	cli, err := cozeloop.NewClient(
		cozeloop.WithAPIToken(os.Getenv("COZLOOP_API_TOKEN")),
		cozeloop.WithWorkspaceID(os.Getenv("COZLOOP_WORKSPACE_ID")),
	)
	if err != nil {
		panic(err)
	}
	defer cli.Close(ctx)

	// 创建 Agentic 模型：使用 ARK_MODEL_ID / ARK_API_KEY 环境变量配置，
	// 并注入服务端工具 web_search，使模型可以联网检索新闻
	am, err := agenticark.New(ctx, &agenticark.Config{
		Model:  os.Getenv("ARK_MODEL_ID"),
		APIKey: os.Getenv("ARK_API_KEY"),
		ServerTools: []*agenticark.ServerToolConfig{
			{
				WebSearch: &responses.ToolWebSearch{
					Type: responses.ToolType_web_search,
				},
			},
		},
	})
	if err != nil {
		log.Fatalf("failed to create agentic model, err=%v", err)
	}

	// 组装 Agent 配置：
	//   - 模型：agenticark
	//   - 本地工具：summarize_news、get_user_location
	//   - ReturnDirectly：summarize_news 被调用后直接返回（无需再让模型解释一遍）
	config := &AgentConfig{
		Model: am,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: []tool.BaseTool{
				&SummarizeNewsTool{},
				&GetUserLocationTool{},
			},
		},
		ToolReturnDirectly: map[string]struct{}{
			summarizeNewsToolName: {},
		},
	}

	// 构建 ReAct Agent（图）
	r, err := NewAgent(ctx, config)
	if err != nil {
		log.Fatalf("failed to create agent, err=%v", err)
	}

	// 构造输入消息：
	//   系统提示：必须先调 get_user_location 获取国家，再用 summarize_news 整理新闻并返回结果
	//   用户消息：询问最近三天的新闻
	input := []*schema.AgenticMessage{
		schema.SystemAgenticMessage("You are a news assistant that helps users search for recent news. " +
			"Before using the `summarize_news` tool, " +
			"You MUST use the `get_user_location` tool to get the user's country. " +
			"You MUST use the `summarize_news` tool to summarize the news and return the result."),
		schema.UserAgenticMessage("What news has been happening in the last three days?"),
	}

	// 注册 AgenticModel 回调：OnEndWithStreamOutput 会实时打印模型的一次完整输出
	// （推理过程、工具调用、服务端工具结果、最终文本等），详见 callback.go
	cb := callbacks.NewHandlerHelper().AgenticModel(&callbacks.AgenticModelCallbackHandler{
		OnEndWithStreamOutput: newAgenticModelCallback().OnEndWithStreamOutput,
	}).Handler()

	// 生成本地工具的描述信息（供模型节点注入，让模型知道有哪些工具可用）
	toolInfos, err := genToolInfos(ctx, config.ToolsConfig)
	if err != nil {
		log.Fatalf("failed to generate tool infos, err=%v", err)
	}

	// 以流式方式调用 Agent：
	//   - WithChatModelOption(model.WithTools(...))：注入工具描述
	//   - WithCallbacks(cb, clc.NewLoopHandler(cli))：同时注册本地回调与 CozeLoop 链路回调
	//   - WithCallbacks(cb)：再注册一次本地回调（示例演示回调可重复注册）
	sr, err := r.Stream(ctx, input,
		WithComposeOptions(
			compose.WithChatModelOption(model.WithTools(toolInfos)),
			compose.WithCallbacks(cb, clc.NewLoopHandler(cli)),
			compose.WithCallbacks(cb),
		))
	if err != nil {
		log.Fatalf("failed to stream, err=%v", err)
	}

	// 收集流式输出的所有消息分片，直到 EOF
	var msgs []*schema.AgenticMessage
	for {
		msg, recvErr := sr.Recv()
		if recvErr != nil {
			if recvErr == io.EOF {
				break
			}
			log.Fatalf("failed to recv, err=%v", recvErr)
		}
		msgs = append(msgs, msg)
	}

	// 将分片合并为完整的 Agentic 消息
	msg, err := schema.ConcatAgenticMessages(msgs)
	if err != nil {
		log.Fatalf("failed to concat messages, err=%v", err)
	}

	printHeader("final output", "\033[36m")

	// 遍历最终消息的 ContentBlock 并分类型打印：
	//   - 函数工具结果：若是 summarize_news，解析其中的新闻列表并格式化输出 JSON
	//   - 其他块（推理、文本、server 工具等）：直接打印
	for _, block := range msg.ContentBlocks {
		switch block.Type {
		case schema.ContentBlockTypeFunctionToolResult:
			switch block.FunctionToolResult.Name {
			case summarizeNewsToolName:
				// 校验 summarize_news 返回的内容非空
				if len(block.FunctionToolResult.Content) == 0 || block.FunctionToolResult.Content[0].Text == nil {
					log.Fatalf("summarize_news returned empty content")
				}

				// 解析模型整理出的结构化新闻列表
				var res *SummarizeNewsToolInput
				if err = sonic.UnmarshalString(block.FunctionToolResult.Content[0].Text.Text, &res); err != nil {
					log.Fatalf("failed to unmarshal function tool result, err=%v", err)
				}

				// 格式化打印新闻列表（缩进 2 空格）
				b, err := sonic.MarshalIndent(res.News, "", "  ")
				if err != nil {
					log.Fatalf("failed to marshal function tool result, err=%v", err)
				}

				fmt.Println(string(b))
			default:
				fmt.Printf("%s\n", block)
			}

		default:
			fmt.Printf("%s\n", block)
		}
	}

	// 等待一段时间，确保 CozeLoop 回调异步上报完成后再退出
	time.Sleep(5 * time.Second)
}
