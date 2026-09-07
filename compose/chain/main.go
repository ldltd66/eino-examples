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

// 本文件演示 eino 的 Chain 编排模式（compose.Chain）。
//
// Chain 是一种线性的、按顺序执行的编排方式，类似于"流水线"模式，
// 数据从第一个节点依次流向最后一个节点。Chain 支持以下组件：
//   - Lambda：自定义处理逻辑的函数节点
//   - Branch：条件分支节点，根据条件选择不同的执行路径
//   - Parallel：并行执行节点，多个子任务同时运行
//   - Passthrough：透传节点，直接将输入传递给下游
//   - Graph/子链：嵌套的 Graph 或 Chain 作为子编排
//
// 执行流程示意：
//
//	input → Lambda(预处理) → Branch(条件分支b1/b2) → Passthrough
//	        → Parallel(role, input) → 子链(模板→模型) → Lambda(提取结果) → output
//
// Chain 最终会被编译为一个 Graph，因此 Chain 本质上是 Graph 的语法糖。
package main

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"os"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/devops/visualize"
	"github.com/cloudwego/eino-examples/internal/gptr"
	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// ========== 环境变量配置 ==========
	openAPIBaseURL := os.Getenv("OPENAI_BASE_URL") // OpenAI 兼容 API 的基础 URL
	openAPIAK := os.Getenv("OPENAI_API_KEY")       // API 密钥
	modelName := os.Getenv("OPENAI_MODEL_NAME")    // 使用的模型名称
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID") // CozeLoop 链路追踪配置，详见 https://loop.coze.cn/open/docs/cozeloop/go-sdk#4a8c980e

	ctx := context.Background()
	var handlers []callbacks.Handler

	// ========== 初始化 CozeLoop 链路追踪 ==========
	// 如果配置了 CozeLoop 的 token 和 workspace，就创建追踪客户端并注册为全局回调处理器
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

	// 将回调处理器注册为全局处理器，所有后续创建的 Graph/Chain/Workflow 都会自动应用
	callbacks.AppendGlobalHandlers(handlers...)

	// ========== 定义条件分支函数 ==========
	// branchCond 是 Branch 节点的条件判断函数
	// 它随机返回 "b1" 或 "b2"，决定后续走哪个分支
	const randLimit = 2
	branchCond := func(ctx context.Context, input map[string]any) (string, error) {
		if rand.Intn(randLimit) == 1 {
			return "b1", nil
		}

		return "b2", nil
	}

	// ========== 定义两个分支的 Lambda ==========
	// 分支 b1：将 role 设为 "cat"
	b1 := compose.InvokableLambda(func(ctx context.Context, kvs map[string]any) (map[string]any, error) {
		logs.Infof("hello in branch lambda 01")
		if kvs == nil {
			return nil, fmt.Errorf("nil map")
		}

		kvs["role"] = "cat"
		return kvs, nil
	})

	// 分支 b2：将 role 设为 "dog"
	b2 := compose.InvokableLambda(func(ctx context.Context, kvs map[string]any) (map[string]any, error) {
		logs.Infof("hello in branch lambda 02")
		if kvs == nil {
			return nil, fmt.Errorf("nil map")
		}

		kvs["role"] = "dog"
		return kvs, nil
	})

	// ========== 构建并行节点 ==========
	// Parallel 节点包含两个并行执行的子任务：
	//   - "role"：从输入中提取 role 值，如果没有则默认为 "bird"
	//   - "input"：固定返回一个问题字符串
	// 两个子任务的输出会合并为一个 map[string]any 传递给下游
	parallel := compose.NewParallel()
	parallel.
		AddLambda("role", compose.InvokableLambda(func(ctx context.Context, kvs map[string]any) (string, error) {
			// 可能根据输入 kvs 动态改变角色（如 dentist/doctor 等）
			role, ok := kvs["role"].(string)
			if !ok || role == "" {
				role = "bird"
			}

			return role, nil
		})).
		AddLambda("input", compose.InvokableLambda(func(ctx context.Context, kvs map[string]any) (string, error) {
			return "你的叫声是怎样的？", nil
		}))

	// ========== 创建 ChatModel 节点 ==========
	// 使用 OpenAI 兼容 API 创建聊天模型
	cm, err := openai.NewChatModel(context.Background(), &openai.ChatModelConfig{
		BaseURL:     openAPIBaseURL,
		APIKey:      openAPIAK,
		Model:       modelName,
		Temperature: gptr.Of(float32(0.7)),
	})
	if err != nil {
		log.Panic(err)
		return
	}

	// ========== 构建角色扮演子链 ==========
	// rolePlayerChain 是一个独立的子链，包含：
	//   1. ChatTemplate：使用 FString 格式化系统消息和用户消息
	//   2. ChatModel：将格式化后的消息发送给模型获取回复
	rolePlayerChain := compose.NewChain[map[string]any, *schema.Message]()
	rolePlayerChain.
		AppendChatTemplate(prompt.FromMessages(schema.FString, schema.SystemMessage(`You are a {role}.`), schema.UserMessage(`{input}`))).
		AppendChatModel(cm)

	// ========== 构建主 Chain ==========
	// 完整执行流程：
	//   1. Lambda（预处理）：查看并透传输入数据
	//   2. Branch：随机选择分支 b1 或 b2，设置不同的 role
	//   3. Passthrough：透传数据（不修改内容）
	//   4. Parallel：并行提取 role 和生成 input
	//   5. 子链（Graph）：用 role 和 input 与 ChatModel 交互
	//   6. Lambda（后处理）：从模型回复中提取文本内容
	chain := compose.NewChain[map[string]any, string]()
	chain.
		AppendLambda(compose.InvokableLambda(func(ctx context.Context, kvs map[string]any) (map[string]any, error) {
			// 预处理 Lambda：查看输入数据并透传
			// 可在此处添加数据校验、日志记录等逻辑
			logs.Infof("in view lambda: %v", kvs)
			return kvs, nil
		})).
		AppendBranch(compose.NewChainBranch(branchCond).AddLambda("b1", b1).AddLambda("b2", b2)).
		AppendPassthrough().
		AppendParallel(parallel).
		AppendGraph(rolePlayerChain).
		AppendLambda(compose.InvokableLambda(func(ctx context.Context, m *schema.Message) (string, error) {
			// 后处理 Lambda：提取模型回复的文本内容
			// 可在此处添加内容审核、格式转换等逻辑
			logs.Infof("in view of messages: %v", m.Content)
			return m.Content, nil
		}))

	// ========== 编译 Chain ==========
	// Compile 将 Chain 编译为 Runnable，可以执行 Invoke/Stream 等操作
	// 参数说明：
	//   - WithGraphCompileCallbacks：注册编译时回调，这里使用 Mermaid 图可视化
	//   - WithGraphName：设置 Graph 名称，用于调试和日志
	r, err := chain.Compile(ctx, compose.WithGraphCompileCallbacks(visualize.NewMermaidGenerator("compose/chain")), compose.WithGraphName("chain"))
	if err != nil {
		log.Panic(err)
		return
	}

	// ========== 执行 Chain ==========
	// Invoke 会依次执行 Chain 中的所有节点，传入空 map 作为初始输入
	output, err := r.Invoke(context.Background(), map[string]any{})
	if err != nil {
		log.Panic(err)
		return
	}

	logs.Infof("output is : %v", output)
}
