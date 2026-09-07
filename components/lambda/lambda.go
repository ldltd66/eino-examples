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

// Package lambda 提供了 Eino 框架中 Lambda 组件的各种使用示例。
// Lambda 是 Eino 中最灵活的组件之一，可以将任意函数封装为可组合的组件，
// 并嵌入到 Chain 或 Graph 中参与流程编排。
// Lambda 支持四种调用模式：
//   - Invokable：同步调用，输入输出为普通类型
//   - Stream：流式输出，返回 StreamReader
//   - Collect：收集流式输入，返回普通类型
//   - Transform：流式输入输出转换
//
// 参考文档：https://www.cloudwego.io/zh/docs/eino/core_modules/components/lambda_guide/
package lambda

import (
	"context"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// INFO: 参考文档 https://www.cloudwego.io/zh/docs/eino/core_modules/components/lambda_guide/

// Options 是自定义选项结构体，用于演示 Lambda 的可选参数传递。
// 在实际使用中，可以根据需要定义任意选项字段。
type Options struct {
	Field1 string
}

// MyOption 是自定义选项函数类型，用于 Lambda 的函数参数模式（functional options）。
// 通过这种模式，可以在调用 Lambda 时灵活地传递额外配置参数。
type MyOption func(*Options)

// MyStruct 是自定义的结构体，用于演示 Lambda 的输入输出类型。
// Lambda 的输入输出可以是任意类型，不限于 Eino 框架的内置类型。
type MyStruct struct {
	ID int `json:"id"`
}

// ExampleOfCreateByAnyLambda 演示了如何使用 compose.AnyLambda 创建一个功能完整的 Lambda。
// AnyLambda 是最完整的 Lambda 创建方式，需要提供四种调用模式的实现函数：
//   - Invoke：同步调用函数，处理输入并返回结果
//   - Stream：流式输出函数，将输入处理后以流式方式返回
//   - Collect：流式收集函数，将流式输入收集并转换为普通输出
//   - Transform：流式转换函数，将流式输入转换为流式输出
//
// 这四种函数覆盖了 Lambda 在 Chain 和 Graph 中可能被调用的所有方式。
// 参数：
//   - input：自定义输入类型 string
//   - opts：可选参数，使用自定义的 MyOption 函数类型
//
// 返回值：
//   - output：自定义输出类型 string
//   - err：错误信息
func ExampleOfCreateByAnyLambda() {
	// input 和 output 类型为自定义的任何类型
	lambda, _ := compose.AnyLambda(
		// Invoke 函数 - 同步调用，处理输入并直接返回结果
		func(ctx context.Context, input string, opts ...MyOption) (output string, err error) {
			// some logic
			return "", nil
		},
		// Stream 函数 - 流式输出，返回 StreamReader 供下游逐块读取
		func(ctx context.Context, input string, opts ...MyOption) (output *schema.StreamReader[string], err error) {
			// some logic
			return nil, nil
		},
		// Collect 函数 - 收集流式输入，将 StreamReader 转换为普通值
		func(ctx context.Context, input *schema.StreamReader[string], opts ...MyOption) (output string, err error) {
			// some logic
			return "", nil
		},
		// Transform 函数 - 流式转换，将 StreamReader 输入转换为 StreamReader 输出
		func(ctx context.Context, input *schema.StreamReader[string], opts ...MyOption) (output *schema.StreamReader[string], err error) {
			// some logic
			return nil, nil
		},
	)
	_ = lambda
}

// ExampleOfCreateByInvokableLambdaWithOptions 演示了如何创建一个支持可选参数的 Invokable Lambda。
// InvokableLambdaWithOption 适用于需要在调用时传递额外配置参数的场景。
// 与 InvokableLambda 不同，它可以接收自定义的 Option 参数。
//
// 参数：
//   - ctx：上下文对象，用于控制请求生命周期
//   - input：输入字符串
//   - opts：可选参数列表，类型为自定义的 MyOption
//
// 返回值：
//   - output：处理后的输出字符串
//   - err：错误信息
func ExampleOfCreateByInvokableLambdaWithOptions() {
	lambda := compose.InvokableLambdaWithOption(
		func(ctx context.Context, input string, opts ...MyOption) (output string, err error) {
			// 处理 opts - 可以根据 opts 中的配置调整处理逻辑
			// some logic
			return "", nil
		},
	)
	_ = lambda
}

// ExampleOfCreateByInvokableLambda 演示了如何创建一个简单的 Invokable Lambda。
// InvokableLambda 是最常用的 Lambda 创建方式，适用于不需要可选参数的同步处理场景。
// 创建的 Lambda 可以直接嵌入到 Chain 或 Graph 中使用。
//
// 参数：
//   - ctx：上下文对象，用于控制请求生命周期和传递请求级信息
//   - input：输入字符串
//
// 返回值：
//   - output：处理后的输出字符串
//   - err：错误信息
func ExampleOfCreateByInvokableLambda() {
	lambda := compose.InvokableLambda(
		func(ctx context.Context, input string) (output string, err error) {
			// some logic
			return "", nil
		},
	)
	_ = lambda
}

// ExampleOfLambdaInChain 演示了如何将 Lambda 嵌入到 Chain 中。
// Chain 是 Eino 中的线性编排工具，可以将多个组件按顺序串联起来。
// Lambda 作为 Chain 的一个节点，可以执行自定义的处理逻辑。
//
// 使用步骤：
//  1. 使用 compose.NewChain 创建一个 Chain，指定输入输出类型
//  2. 使用 AppendLambda 将 Lambda 添加到 Chain 中
//  3. Chain 可以继续添加其他组件（如 Model、Retriever 等）
//
// Chain 会自动处理组件之间的类型匹配和数据流转。
func ExampleOfLambdaInChain() {
	chain := compose.NewChain[string, string]()
	chain.AppendLambda(compose.InvokableLambda(func(ctx context.Context, input string) (string, error) {
		// some logic - 执行自定义的字符串处理逻辑
		return "", nil
	}))

	_ = chain
}

// ExampleOfLambdaInGraph 演示了如何将 Lambda 作为节点添加到 Graph 中。
// Graph 是 Eino 中的有向无环图（DAG）编排工具，支持复杂的分支和并行流程。
// Lambda 可以作为 Graph 中的一个节点，执行自定义处理逻辑。
//
// 使用步骤：
//  1. 使用 compose.NewGraph 创建一个 Graph，指定输入输出类型
//  2. 使用 AddLambdaNode 将 Lambda 作为节点添加到 Graph 中
//  3. 可以通过 AddEdge 等方法连接节点，构建完整的处理流程
//
// Graph 的节点可以是任何 Eino 组件（Model、Retriever、Tool、Lambda 等）。
func ExampleOfLambdaInGraph() {
	graph := compose.NewGraph[string, *MyStruct]()
	graph.AddLambdaNode(
		"node1",
		compose.InvokableLambda(func(ctx context.Context, input string) (*MyStruct, error) {
			// some logic - 将输入字符串转换为 MyStruct 结构体
			return &MyStruct{ID: 1}, nil
		}),
	)

	_ = graph
}

// ExampleOfToListLambda 演示了如何使用 compose.ToList Lambda 进行类型转换。
// ToList 是一个内置的 Lambda 工厂函数，用于将单个值包装为切片。
// 这在连接不同组件时非常有用，例如 ChatModel 返回单个 *schema.Message，
// 但下游组件期望接收 []*schema.Message 切片类型。
//
// 使用场景：
//   - ChatModel 返回 *schema.Message，但 Chain 的下一个组件期望 []*schema.Message
//   - 需要在组件之间进行类型适配时
//
// 参数：
//   - [*schema.Message]：泛型参数，指定要包装的元素类型
func ExampleOfToListLambda() {
	chatModel, _ := openai.NewChatModel(context.Background(), &openai.ChatModelConfig{
		Model:  "gpt-4o",
		APIKey: "",
	})

	// 创建一个 ToList Lambda，将单个 *schema.Message 包装为 []*schema.Message 切片
	lambda := compose.ToList[*schema.Message]()

	// 在 Chain 中使用，解决 ChatModel 输出类型与下游组件输入类型不匹配的问题
	chain := compose.NewChain[[]*schema.Message, []*schema.Message]()
	chain.AppendChatModel(chatModel) // chatModel 返回 *schema.Message（单个消息）
	chain.AppendLambda(lambda)       // Lambda 将 *schema.Message 转换为 []*schema.Message（切片）

	_ = chain
}

// ExampleOfMessageParserLambda 演示了如何使用 compose.MessageParser Lambda 从消息中解析 JSON 内容。
// MessageParser 是一个内置的 Lambda 工厂函数，用于从 *schema.Message 的 Content 字段
// 中解析 JSON 数据，并转换为指定的结构体类型。
//
// 使用步骤：
//  1. 使用 schema.NewMessageJSONParser 创建 JSON 解析器，指定目标类型
//  2. 使用 compose.MessageParser 将解析器包装为 Lambda
//  3. 将 Lambda 嵌入 Chain 中，实现消息到结构体的自动转换
//
// 配置说明：
//   - ParseFrom：指定从消息的哪个字段解析（Content 或 ToolCall）
//   - ParseKeyPath：指定 JSON 的子字段路径，例如 "key.sub.grandsub" 只解析嵌套字段
//
// 参数：
//   - [*MyStruct]：泛型参数，指定解析的目标结构体类型
//
// 返回值：
//   - parsed：解析后的 MyStruct 结构体指针，包含解析出的字段值
func ExampleOfMessageParserLambda() {
	// 创建解析器，配置从消息的 Content 字段解析 JSON
	parser := schema.NewMessageJSONParser[*MyStruct](&schema.MessageJSONParseConfig{
		ParseFrom:    schema.MessageParseFromContent, // 从 Content 字段解析
		ParseKeyPath: "",                             // 如果仅需要 parse 子字段，可用 "key.sub.grandsub"
	})

	// 创建解析 Lambda，将解析器包装为可在 Chain 中使用的组件
	parserLambda := compose.MessageParser(parser)

	// 在 Chain 中使用，实现 *schema.Message -> *MyStruct 的自动转换
	chain := compose.NewChain[*schema.Message, *MyStruct]()
	chain.AppendLambda(parserLambda)

	// 使用示例：编译 Chain 并执行调用
	runner, _ := chain.Compile(context.Background())
	parsed, _ := runner.Invoke(context.Background(), &schema.Message{
		Content: `{"id": 1}`, // 消息的 Content 字段包含 JSON 数据
	})
	// parsed.ID == 1 - 解析器自动将 JSON 转换为 MyStruct 结构体

	_ = parsed
}
