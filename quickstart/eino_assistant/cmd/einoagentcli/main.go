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

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/cloudwego/eino-ext/callbacks/apmplus"
	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/callbacks/langfuse"
	"github.com/cloudwego/eino-ext/devops"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/eino/einoagent"
	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/pkg/env"
	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/pkg/mem"
)

// einoagentcli 是 eino-assistant 的命令行交互入口程序。
//
// 它通过标准输入/输出提供交互式对话：用户输入一句话，Agent 流式返回回答。
// 使用说明：
//
//	go run ./cmd/einoagentcli
//	(可选) -id 指定会话 ID，用于多会话隔离，默认随机生成
//
// 主要流程：
//  1. 初始化可视化调试（devops）、日志回调及可观测性回调（APMPlus/Langfuse/CozeLoop）
//  2. 构建 EinoAgent 图（ReAct 智能体 + Redis 向量检索 RAG）
//  3. 循环读取用户输入并调用 RunAgent 流式获取回答，同时保存对话历史
var id = flag.String("id", "", "conversation id")

var memory = mem.GetDefaultMemory()

var cbHandler callbacks.Handler

func main() {
	flag.Parse()

	// 开启 Eino 的可视化调试能力
	err := devops.Init(context.Background())
	if err != nil {
		log.Printf("[eino dev] init failed, err=%v", err)
		return
	}

	if *id == "" {
		*id = strconv.Itoa(rand.Intn(1000000))
	}

	ctx := context.Background()

	err = Init()
	if err != nil {
		log.Printf("[eino agent] init failed, err=%v", err)
		return
	}

	// 开始交互式对话
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Printf("🧑‍ : ")
		input, err := reader.ReadString('\n')
		if err != nil {
			fmt.Printf("Error reading input: %v\n", err)
			return
		}

		input = strings.TrimSpace(input)
		if input == "" || input == "exit" || input == "quit" {
			return
		}

		// 调用 RunAgent 处理输入
		sr, err := RunAgent(ctx, *id, input)
		if err != nil {
			fmt.Printf("Error from RunAgent: %v\n", err)
			continue
		}

		// 打印响应
		fmt.Print("🤖 : ")
		for {
			msg, err := sr.Recv()
			if err != nil {
				if err == io.EOF {
					break
				}
				fmt.Printf("Error receiving message: %v\n", err)
				break
			}
			fmt.Print(msg.Content)
		}
		fmt.Println()
		fmt.Println()
	}
}

// Init 初始化 Eino Agent CLI 应用。
// 主要完成以下工作：
// 1. 检查必要的环境变量
// 2. 初始化日志文件
// 3. 配置本地日志回调处理器
// 4. 初始化全局可观测性回调（APMPlus、Langfuse、CozeLoop）
func Init() error {
	// 检查必需的环境变量：大模型配置
	// ARK_CHAT_MODEL: 豆包聊天模型名称
	// ARK_EMBEDDING_MODEL: 豆包向量模型名称
	// ARK_API_KEY: 豆包 API 密钥
	env.MustHasEnvs("ARK_CHAT_MODEL", "ARK_EMBEDDING_MODEL", "ARK_API_KEY")

	// 创建日志目录和文件，用于记录 Agent 运行日志
	ctx := context.Background()
	os.MkdirAll("log", 0o755)
	var f *os.File
	f, err := os.OpenFile("log/eino.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return err
	}

	// 配置本地日志回调处理器
	// Detail: 是否记录详细信息
	// Debug: 是否以 JSON 格式记录完整输入输出
	cbConfig := &LogCallbackConfig{
		Detail: true,
		Writer: f,
	}
	if os.Getenv("DEBUG") == "true" {
		cbConfig.Debug = true
	}
	// 创建日志回调处理器，用于 WithCallbacks 选项
	cbHandler = LogCallback(cbConfig)

	// 初始化全局可观测性回调处理器列表
	// 支持多个可观测性平台，按需启用
	callbackHandlers := make([]callbacks.Handler, 0)

	// 配置 APMPlus（火山引擎应用性能监控）
	// 用于追踪 LLM 调用链路、性能指标
	if os.Getenv("APMPLUS_APP_KEY") != "" {
		region := os.Getenv("APMPLUS_REGION")
		if region == "" {
			region = "cn-beijing"
		}
		fmt.Println("[eino agent] INFO: use apmplus as callback, watch at: https://console.volcengine.com/apmplus-server")
		cbh, _, err := apmplus.NewApmplusHandler(&apmplus.Config{
			Host:        fmt.Sprintf("apmplus-%s.volces.com:4317", region),
			AppKey:      os.Getenv("APMPLUS_APP_KEY"),
			ServiceName: "eino-assistant",
			Release:     "release/v0.0.1",
		})
		if err != nil {
			log.Fatal(err)
		}
		callbackHandlers = append(callbackHandlers, cbh)
	}

	// 配置 Langfuse（开源 LLM 可观测性平台）
	// 用于追踪、分析和调试 LLM 应用
	if os.Getenv("LANGFUSE_PUBLIC_KEY") != "" && os.Getenv("LANGFUSE_SECRET_KEY") != "" {
		fmt.Println("[eino agent] INFO: use langfuse as callback, watch at: https://cloud.langfuse.com")
		cbh, _ := langfuse.NewLangfuseHandler(&langfuse.Config{
			Host:      "https://cloud.langfuse.com",
			PublicKey: os.Getenv("LANGFUSE_PUBLIC_KEY"),
			SecretKey: os.Getenv("LANGFUSE_SECRET_KEY"),
			Name:      "Eino Assistant",
			Public:    true,
			Release:   "release/v0.0.1",
			UserID:    "eino_god",
			Tags:      []string{"eino", "assistant"},
		})
		callbackHandlers = append(callbackHandlers, cbh)
	}

	// 配置 CozeLoop（扣子循环）
	// 用于 Agent 调试和追踪
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			panic(err)
		}
		defer client.Close(ctx)
		callbackHandlers = append(callbackHandlers, clc.NewLoopHandler(client))
	}

	// 注册全局回调处理器
	// 所有 Agent 调用都会触发这些回调
	if len(callbackHandlers) > 0 {
		callbacks.InitCallbackHandlers(callbackHandlers)
	}

	return nil
}

// RunAgent 以单次对话的方式运行 Agent，返回流式结果读取器。
// 流程：构建 Agent 图 -> 获取历史对话 -> 构造输入 -> 流式调用 ->
// 拷贝成两条流，一条返回给调用方实时打印，一条在后台协程中汇总保存到记忆。
func RunAgent(ctx context.Context, id, msg string) (*schema.StreamReader[*schema.Message], error) {
	// 1. 构建 Agent Graph
	runner, err := einoagent.BuildEinoAgent(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to build agent graph: %w", err)
	}
	// 2. 获取历史对话

	conversation := memory.GetConversation(id, true)
	// 3. 构造输入

	userMessage := &einoagent.UserMessage{
		ID:      id,
		Query:   msg,
		History: conversation.GetMessages(),
	}
	// 4. 流式调用
	sr, err := runner.Stream(ctx, userMessage, compose.WithCallbacks(cbHandler))
	if err != nil {
		return nil, fmt.Errorf("failed to stream: %w", err)
	}
	// 5. 复制流：一个用于输出，一个用于保存历史
	srs := sr.Copy(2)
	// 6. 后台协程保存对话历史
	go func() {
		// 用于保存到记忆
		fullMsgs := make([]*schema.Message, 0)

		defer func() {
			// 用完关闭该流
			srs[1].Close()

			// 将用户输入追加到历史
			conversation.Append(schema.UserMessage(msg))

			fullMsg, err := schema.ConcatMessages(fullMsgs)
			if err != nil {
				fmt.Println("error concatenating messages: ", err.Error())
			}
			// 将 Agent 回复追加到历史
			conversation.Append(fullMsg)
		}()

	outer:
		for {
			select {
			case <-ctx.Done():
				fmt.Println("context done", ctx.Err())
				return
			default:
				chunk, err := srs[1].Recv()
				if err != nil {
					if errors.Is(err, io.EOF) {
						break outer
					}
				}

				fullMsgs = append(fullMsgs, chunk)
			}
		}
	}()

	return srs[0], nil // 返回另一个流给调用
}

// LogCallbackConfig 配置日志回调行为。
// Detail 是否记录输入输出的详细内容，Debug 是否以缩进 JSON 格式输出，Writer 日志写入目标。
type LogCallbackConfig struct {
	Detail bool
	Debug  bool
	Writer io.Writer
}

// LogCallback 基于 callbacks.NewHandlerBuilder 构造一个日志回调处理器。
// 在每个组件的 Start/End 事件发生时，向 Writer 输出组件信息和输入输出内容。
func LogCallback(config *LogCallbackConfig) callbacks.Handler {
	if config == nil {
		config = &LogCallbackConfig{
			Detail: true,
			Writer: os.Stdout,
		}
	}
	if config.Writer == nil {
		config.Writer = os.Stdout
	}
	builder := callbacks.NewHandlerBuilder()
	builder.OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
		fmt.Fprintf(config.Writer, "[view]: start [%s:%s:%s]\n", info.Component, info.Type, info.Name)
		if config.Detail {
			var b []byte
			if config.Debug {
				b, _ = json.MarshalIndent(input, "", "  ")
			} else {
				b, _ = json.Marshal(input)
			}
			fmt.Fprintf(config.Writer, "%s\n", string(b))
		}
		return ctx
	})
	builder.OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
		fmt.Fprintf(config.Writer, "[view]: end [%s:%s:%s]\n", info.Component, info.Type, info.Name)
		return ctx
	})
	return builder.Build()
}
