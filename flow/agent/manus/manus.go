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

// Package main 演示一个 OpenManus 风格的"全能型" Agent，可自主完成各类复杂任务。
//
// 核心特性：
//   - 图编排：InputConverter -> ChatModel -> 分支(有工具调用? -> ToolsNode；无 -> Human) ->
//     Human 分支(用户是否补充输入? -> 回 ChatModel；否 -> OutputConverter) -> END
//   - 工具能力：浏览器操作（browseruse + DuckDuckGo 搜索）、命令行（Docker 沙箱内的
//     Python 执行器 + 文本编辑器）
//   - 人机协同：每个节点（Human）支持中断，在主循环中询问用户是否继续/补充输入，
//     通过 CheckpointStore 恢复执行
//   - 可观测性：可选接入 Langfuse 与 CozeLoop 链路追踪，并内置终端日志回调
//
// 运行前需配置环境变量：OPENAI_API_KEY / OPENAI_MODEL_NAME / OPENAI_BASE_URL，
// 可选配置 LANGFUSE_HOST、LANGFUSE_PUBLIC_KEY、LANGFUSE_SECRET_KEY、COZELOOP_API_TOKEN、COZELOOP_WORKSPACE_ID。
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/callbacks/langfuse"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino-ext/components/tool/browseruse"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino-ext/components/tool/commandline/sandbox"
	"github.com/cloudwego/eino-ext/components/tool/duckduckgo/v2"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"
	"github.com/google/uuid"
)

// 全局配置变量，均在 init() 中从环境变量读取。
var (
	langfuseHost      string // Langfuse 服务地址
	langfusePublicKey string // Langfuse 公钥
	langfuseSecretKey string // Langfuse 私钥

	openaiAPIKey  string // OpenAI API Key
	openaiModel   string // OpenAI 模型名
	openaiBaseURL string // OpenAI Base URL

	cozeloopApiToken    string // CozeLoop API Token
	cozeloopWorkspaceID string // CozeLoop 工作空间 ID

	input string // 初始用户任务
)

// init 从环境变量加载全局配置，并设置默认的初始任务。
func init() {
	// Langfuse 可观测性配置（可选）
	langfuseHost = os.Getenv("LANGFUSE_HOST")
	langfusePublicKey = os.Getenv("LANGFUSE_PUBLIC_KEY")
	langfuseSecretKey = os.Getenv("LANGFUSE_SECRET_KEY")

	// OpenAI 模型配置
	openaiAPIKey = os.Getenv("OPENAI_API_KEY")
	openaiModel = os.Getenv("OPENAI_MODEL_NAME")
	openaiBaseURL = os.Getenv("OPENAI_BASE_URL")

	// CozeLoop 可观测性配置（可选）
	cozeloopApiToken = os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID = os.Getenv("COZELOOP_WORKSPACE_ID") // use cozeloop trace, from https://loop.coze.cn/open/docs/cozeloop/go-sdk#4a8c980e

	// 默认初始任务：询问 "what is eino?"
	input = "what is eino?"
}

// main 是 Manus 示例的入口：初始化工具与模型、注册观测回调，然后进入
// "调用 Agent -> 若被中断则询问用户是否继续" 的循环，直到 Agent 完成并输出最终结果。
func main() {
	ctx := context.Background()

	// init tools
	// 初始化工具：Docker 沙箱（供命令行工具使用，退出时清理）、命令行工具、浏览器工具
	sb := newSandbox(ctx)
	defer sb.Cleanup(ctx)
	commandlineTools := newCommandLineTools(ctx, sb)
	browserTool := newBrowserTool(ctx)
	defer browserTool.Cleanup()

	// init chat model
	// 创建聊天模型，并为其绑定全部工具（命令行工具 + 浏览器工具）
	cm := newChatModel(ctx)
	cm = bindTools(ctx, cm, append(commandlineTools, browserTool))

	// init and register callback handlers for logging and tracing
	// 初始化并注册回调处理器：Langfuse 链路追踪（可选）、CozeLoop 链路追踪（可选）、终端日志
	var handlers []callbacks.Handler
	if len(langfuseHost) > 0 {
		langfuseHandler, flusher := newLangfuseHandler()
		handlers = append(handlers, langfuseHandler)
		defer flusher()
	}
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
	handlers = append(handlers, newLogHandler())
	callbacks.AppendGlobalHandlers(handlers...)

	// compose graph
	// 编排 Agent 图（含 Human 中断节点与 Checkpoint 持久化）
	agent := composeAgent(ctx, cm, browserTool, commandlineTools)

	// init langfuse trace
	// 初始化 Langfuse trace，使用新的 UUID 作为 trace ID
	ctx = langfuse.SetTrace(ctx, langfuse.WithID(uuid.New().String()))

	var userInput string
	for {
		// 调用 Agent；若在 Human 节点被中断，则从 err 中解析出中断信息
		result, err := agent.Invoke(ctx, input,
			compose.WithCheckPointID("1"),
			compose.WithStateModifier(func(ctx context.Context, path compose.NodePath, s any) error {
				s.(*state).UserInput = userInput
				return nil
			}),
			compose.WithRuntimeMaxSteps(20),
		)
		// 若本次执行在 Human 节点被中断，则提示用户决定下一步
		info, ok := compose.ExtractInterruptInfo(err)
		if ok {
			s := info.State.(*state)
			// 打印模型当前的输出
			fmt.Printf("ChatModel Output: %s\n", s.History[len(s.History)-1].Content)
			fmt.Print("Do you want to continue? (y/n): ")
			reader := bufio.NewReader(os.Stdin)
			response, _ := reader.ReadString('\n')
			response = strings.TrimSpace(response)

			// 用户选择继续：收集新的输入；否则传空字符串以结束流程
			if strings.ToLower(response) == "y" {
				fmt.Print("Please enter your query: ")
				userInput, _ = reader.ReadString('\n')
				userInput = strings.TrimSpace(userInput)
			} else {
				userInput = ""
			}
			continue // 从 Checkpoint 恢复，携带新的 userInput 继续执行
		}
		if err != nil {
			log.Printf("agent run error: %v", err)
			return
		}
		// 执行完成，输出最终结果
		fmt.Printf("[FinalResult]: %s", result)
		break
	}
}

// state 是图的本地状态，在整个执行周期内持久存在。
// 字段说明:
//   - History: 累积的完整对话历史（含各节点产生的消息）
//   - UserInput: Human 中断恢复时，用户新补充的输入
type state struct {
	History   []*schema.Message
	UserInput string
}

// 图中各节点的 Key
const (
	NodeKeyInputConvert  = "InputConverter"  // 将用户字符串输入转换为消息列表
	NodeKeyChatModel     = "ChatModel"       // 聊天模型节点
	NodeKeyToolsNode     = "ToolsNode"       // 工具节点
	NodeKeyHuman         = "Human"           // 人机交互节点（可中断）
	NodeKeyOutputConvert = "OutputConverter" // 将最终消息转换为字符串输出
)

// composeAgent 编排 Manus Agent 图，返回编译后的可运行体（输入字符串，输出字符串）。
//
// 图结构：
//
//	START -> InputConverter -> ChatModel -> 分支:
//	  - 有工具调用 -> ToolsNode -> ChatModel（继续循环）
//	  - 无工具调用 -> Human -> 分支:
//	      - 用户有补充输入 -> ChatModel（继续执行）
//	      - 用户无补充输入 -> OutputConverter -> END
//
// 此外：
//   - ToolsNode 使用 state post-handler 追加"下一步"引导提示词
//     （若上一步调用了浏览器工具，则附带浏览器当前状态截图）
//   - 编译时启用 Checkpoint（inMemoryStore）并在 Human 节点前支持中断
//
// 参数:
//   - ctx: 上下文
//   - cm: 已绑定工具的聊天模型
//   - browserTool: 浏览器工具（用于读取浏览器状态）
//   - tools: 命令行等工具列表
//
// 返回值: 编译完成的可运行 Agent
func composeAgent(ctx context.Context,
	cm model.BaseChatModel,
	browserTool *browseruse.Tool,
	tools []tool.BaseTool,
) compose.Runnable[string, string] {
	// 注册本地状态类型，使图支持 Checkpoint 持久化
	err := compose.RegisterSerializableType[state]("my state")
	if err != nil {
		log.Fatal(err)
	}

	// 创建图：输入为 string，输出为 string；本地状态为 state
	g := compose.NewGraph[string, string](compose.WithGenLocalState(func(ctx context.Context) *state {
		return &state{History: []*schema.Message{}}
	}))

	// register nodes
	// InputConverter 节点：把用户字符串转换为 [系统提示词, 用户消息]
	err = g.AddLambdaNode(NodeKeyInputConvert, compose.InvokableLambda(func(ctx context.Context, input string) (output []*schema.Message, err error) {
		return []*schema.Message{
			schema.SystemMessage(systemPrompt),
			schema.UserMessage(input),
		}, nil
	}), compose.WithNodeName(NodeKeyInputConvert))
	if err != nil {
		log.Fatal(err)
	}

	err = g.AddChatModelNode(
		NodeKeyChatModel,
		cm,
		compose.WithNodeName(NodeKeyChatModel),
		// append other node's output to History and load History to llm input
		compose.WithStatePreHandler(func(ctx context.Context, in []*schema.Message, state *state) ([]*schema.Message, error) {
			state.History = append(state.History, in...)
			return state.History, nil
		}),
		compose.WithStatePostHandler(func(ctx context.Context, out *schema.Message, state *state) (*schema.Message, error) {
			state.History = append(state.History, out)
			return out, nil
		}),
	)
	if err != nil {
		log.Fatal(err)
	}

	// 创建工具节点：命令行工具 + 浏览器工具
	toolsNode, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{Tools: append(tools, browserTool)})
	if err != nil {
		log.Fatal(err)
	}
	err = g.AddToolsNode(
		NodeKeyToolsNode,
		toolsNode,
		compose.WithNodeName(NodeKeyToolsNode),
		compose.WithStatePostHandler(appendNextPrompt(ctx, browserTool)),
	)
	if err != nil {
		log.Fatal(err)
	}

	// Human 节点：人机交互的中断点。
	// post-handler 中，若用户在中断时补充了输入（state.UserInput 非空），
	// 则用该输入替换本轮消息，驱动 Agent 继续执行
	err = g.AddLambdaNode(NodeKeyHuman, compose.InvokableLambda(func(ctx context.Context, input *schema.Message) (output []*schema.Message, err error) {
		return []*schema.Message{input}, nil
	}), compose.WithNodeName(NodeKeyHuman),
		compose.WithStatePostHandler(func(ctx context.Context, in []*schema.Message, state *state) ([]*schema.Message, error) {
			if len(state.UserInput) > 0 {
				return []*schema.Message{schema.UserMessage(state.UserInput)}, nil
			}
			return in, nil
		}))
	if err != nil {
		log.Fatal(err)
	}

	// OutputConverter 节点：取最后一条消息的文本作为最终结果字符串
	err = g.AddLambdaNode(NodeKeyOutputConvert, compose.InvokableLambda(func(ctx context.Context, input []*schema.Message) (output string, err error) {
		return input[len(input)-1].Content, nil
	}))
	if err != nil {
		log.Fatal(err)
	}

	// compose graph
	// 编排各节点之间的边与分支
	err = g.AddEdge(compose.START, NodeKeyInputConvert)
	if err != nil {
		log.Fatal(err)
	}
	err = g.AddEdge(NodeKeyInputConvert, NodeKeyChatModel)
	if err != nil {
		log.Fatal(err)
	}
	// ChatModel 分支：有工具调用 -> 工具节点；否则进入人机交互节点
	err = g.AddBranch(NodeKeyChatModel, compose.NewGraphBranch(func(ctx context.Context, in *schema.Message) (endNode string, err error) {
		if len(in.ToolCalls) > 0 {
			return NodeKeyToolsNode, nil
		}
		return NodeKeyHuman, nil
	}, map[string]bool{
		NodeKeyToolsNode: true,
		NodeKeyHuman:     true,
	}))
	if err != nil {
		log.Fatal(err)
	}
	// Human 分支：最后一条是用户消息（用户有补充）-> 回到 ChatModel；否则输出结果
	err = g.AddBranch(NodeKeyHuman, compose.NewGraphBranch(func(ctx context.Context, in []*schema.Message) (endNode string, err error) {
		if in[len(in)-1].Role == schema.User {
			return NodeKeyChatModel, nil
		}
		return NodeKeyOutputConvert, nil
	}, map[string]bool{
		NodeKeyChatModel:     true,
		NodeKeyOutputConvert: true,
	}))
	// 工具执行完后回到 ChatModel 继续推理
	err = g.AddEdge(NodeKeyToolsNode, NodeKeyChatModel)
	if err != nil {
		log.Fatal(err)
	}
	err = g.AddEdge(NodeKeyOutputConvert, compose.END)
	if err != nil {
		log.Fatal(err)
	}

	// 编译图：启用 CheckpointStore（内存实现），并配置在 Human 节点之前触发中断
	runner, err := g.Compile(ctx, compose.WithCheckPointStore(newInMemoryStore()), compose.WithInterruptBeforeNodes([]string{NodeKeyHuman}))
	if err != nil {
		log.Fatal(err)
	}

	return runner
}

// bindTools 为模型绑定全部工具。
// 流程：提取每个工具的 ToolInfo，然后调用模型 WithTools 返回绑定后的新模型。
// 参数:
//   - ctx: 上下文
//   - cm: 支持工具调用的聊天模型
//   - tools: 待绑定的工具列表
//
// 返回值: 绑定工具后的模型
func bindTools(ctx context.Context, cm model.ToolCallingChatModel, tools []tool.BaseTool) model.ToolCallingChatModel {
	// 收集所有工具的描述信息
	infos := make([]*schema.ToolInfo, 0, len(tools))
	for _, t := range tools {
		info, err := t.Info(ctx)
		if err != nil {
			log.Fatal("get tool info of fail: ", err)
		}
		infos = append(infos, info)
	}

	// 将工具信息绑定到模型
	ncm, err := cm.WithTools(infos)
	if err != nil {
		log.Fatal("bind tools fail: ", err)
	}
	return ncm
}

// appendNextPrompt 构造工具节点输出后的"下一步引导"添加函数。
// 若上一次工具调用是浏览器操作，则从浏览器读取当前状态（URL、标签页、滚动位置、截图等），
// 附加一个基于浏览器状态的下一步引导消息；否则追加通用的下一步引导消息。
// 参数:
//   - ctx: 上下文
//   - browserTool: 浏览器工具（用于获取当前状态）
//
// 返回值: 工具节点的 state post-handler，在工具执行后向输出追加引导消息
func appendNextPrompt(ctx context.Context, browserTool *browseruse.Tool) func(ctx context.Context, toolsNodeOutput []*schema.Message, state *state) ([]*schema.Message, error) {
	info, err := browserTool.Info(ctx)
	if err != nil {
		log.Fatal("get browser tool info fail: ", err)
	}
	return func(ctx context.Context, toolsNodeOutput []*schema.Message, state *state) ([]*schema.Message, error) {
		// append next prompt step prompt
		// if call browser tool -> get browser state and append
		// else append common prompt
		if len(state.History) == 0 {
			return toolsNodeOutput, nil
		}

		llmToolCallMessage := state.History[len(state.History)-1]
		for _, tc := range llmToolCallMessage.ToolCalls {
			if tc.Function.Name == info.Name {
				bState, err := browserTool.GetCurrentState()
				if err != nil {
					return nil, fmt.Errorf("failed to get browser tool state: %w", err)
				}
				bPrompt, err := formatBrowserToolPrompt(ctx, bState)
				if err != nil {
					return nil, fmt.Errorf("failed to format browser tool prompt: %w", err)
				}
				return append(toolsNodeOutput, bPrompt), nil
			}
		}

		return append(toolsNodeOutput, schema.UserMessage(nextStepPrompt)), nil
	}
}

// formatBrowserToolPrompt 将浏览器当前状态格式化为一条用户消息，供模型规划下一步操作。
// 消息中包含当前 URL、标签页、视口上下内容、滚动距离等信息；
// 若浏览器有截图，则以图片 URL（base64 data URI）的形式附加到 MultiContent 中。
// 参数:
//   - ctx: 上下文
//   - bs: 浏览器当前状态
//
// 返回值:
//   - *schema.Message: 格式化后的用户消息（含文本，可能有截图图片）
//   - error: 状态为空或模板格式化失败时返回错误
func formatBrowserToolPrompt(ctx context.Context, bs *browseruse.BrowserState) (*schema.Message, error) {
	if bs == nil {
		return nil, fmt.Errorf("browser state is nil")
	}
	messages, err := schema.UserMessage(browserNextStepPrompt).Format(ctx, map[string]any{
		"url_placeholder":           bs.URL,
		"tabs_placeholder":          fmt.Sprintf("%+v", bs.Tabs),
		"content_above_placeholder": bs.ScrollInfo.PixelsAbove,
		"content_below_placeholder": bs.ScrollInfo.PixelsBelow,
		"results_placeholder":       "",
	}, schema.FString)
	if err != nil {
		return nil, err
	}
	message := messages[0]
	if len(bs.Screenshot) > 0 {
		message = schema.UserMessage("")
		message.MultiContent = append(message.MultiContent,
			schema.ChatMessagePart{
				Type: schema.ChatMessagePartTypeText,
				Text: messages[0].Content,
			},
			schema.ChatMessagePart{
				Type: schema.ChatMessagePartTypeText,
				Text: "Current browser screenshot:",
			},
			schema.ChatMessagePart{
				Type: schema.ChatMessagePartTypeImageURL,
				ImageURL: &schema.ChatMessageImageURL{
					URL: "data:image/png;base64," + bs.Screenshot,
				},
			})
	}
	return message, nil
}

// newLangfuseHandler 创建 Langfuse 回调处理器。
// 返回值:
//   - *langfuse.CallbackHandler: Langfuse 回调
//   - func(): 结束时的 flush 函数（确保数据上报后再退出）
func newLangfuseHandler() (*langfuse.CallbackHandler, func()) {
	return langfuse.NewLangfuseHandler(&langfuse.Config{
		Host:      langfuseHost,
		PublicKey: langfusePublicKey,
		SecretKey: langfuseSecretKey,
	})
}

// newChatModel 创建 OpenAI 聊天模型（温度固定为 0，保证确定性输出）。
// 参数:
//   - ctx: 上下文
//
// 返回值: 支持工具调用的聊天模型
func newChatModel(ctx context.Context) model.ToolCallingChatModel {
	var cm model.ToolCallingChatModel
	var err error
	var temp float32 = 0
	cm, err = openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:      openaiAPIKey,
		BaseURL:     openaiBaseURL,
		Model:       openaiModel,
		Temperature: &temp,
	})
	if err != nil {
		log.Fatal(err)
	}
	return cm
}

// newSandbox 创建并启动一个 Docker 沙箱（python:3.9-slim 镜像），供命令行工具安全执行代码。
// 沙箱配置了资源限制（内存 512MB、单 CPU、禁网、30 秒超时）。
// 参数:
//   - ctx: 上下文
//
// 返回值: 已创建好的沙箱实例
func newSandbox(ctx context.Context) *sandbox.DockerSandbox {
	sb, err := sandbox.NewDockerSandbox(ctx, &sandbox.Config{
		Image:          "python:3.9-slim",
		HostName:       "sandbox",
		WorkDir:        "/workspace",
		MemoryLimit:    512 * 1024 * 1024,
		CPULimit:       1.0,
		NetworkEnabled: false,
		Timeout:        time.Second * 30,
	})
	if err != nil {
		log.Fatal(err)
	}
	err = sb.Create(ctx)
	if err != nil {
		log.Fatal(err)
	}
	return sb
}

// newCommandLineTools 创建命令行工具集：字符串替换编辑器 + Python 执行器（都在沙箱内运行）。
// 参数:
//   - ctx: 上下文
//   - sb: 沙箱操作器
//
// 返回值: 工具列表（编辑器、Python 执行器）
func newCommandLineTools(ctx context.Context, sb commandline.Operator) []tool.BaseTool {
	et, err := commandline.NewStrReplaceEditor(ctx, &commandline.EditorConfig{Operator: sb})
	if err != nil {
		log.Fatal(err)
	}
	pt, err := commandline.NewPyExecutor(ctx, &commandline.PyExecutorConfig{Command: "python3", Operator: sb})
	if err != nil {
		log.Fatal(err)
	}
	return []tool.BaseTool{et, pt}
}

// newBrowserTool 创建浏览器操作工具（browseruse），内置 DuckDuckGo 搜索，
// 并指定提取页面信息用的聊天模型。
// 参数:
//   - ctx: 上下文
//
// 返回值: 浏览器工具实例
func newBrowserTool(ctx context.Context) *browseruse.Tool {
	ddgs, err := duckduckgo.NewSearch(ctx, &duckduckgo.Config{Timeout: time.Second * 30})
	if err != nil {
		log.Fatal(err)
	}

	t, err := browseruse.NewBrowserUseTool(ctx, &browseruse.Config{
		Headless:           false,
		DisableSecurity:    false,
		ExtraChromiumArgs:  nil,
		ChromeInstancePath: "",
		ProxyServer:        "",
		DDGSearchTool:      ddgs,
		ExtractChatModel:   newChatModel(ctx),
		Logf:               log.Printf,
	})
	if err != nil {
		log.Fatal(err)
	}
	return t
}

// newInMemoryStore 创建基于内存的 Checkpoint 存储。
// 返回: 空的内存存储实例
func newInMemoryStore() *inMemoryStore {
	return &inMemoryStore{m: make(map[string][]byte)}
}

// inMemoryStore 是 Checkpoint 存储的内存实现（进程内 map），用于演示中断恢复。
type inMemoryStore struct {
	m map[string][]byte
}

// Get 按 Checkpoint ID 读取序列化的检查点数据。
// 返回值: 数据、是否存在、错误
func (i *inMemoryStore) Get(ctx context.Context, checkPointID string) ([]byte, bool, error) {
	data, ok := i.m[checkPointID]
	return data, ok, nil
}

// Set 按 Checkpoint ID 保存序列化的检查点数据。
func (i *inMemoryStore) Set(ctx context.Context, checkPointID string, checkPoint []byte) error {
	i.m[checkPointID] = checkPoint
	return nil
}
