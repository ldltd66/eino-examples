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

// 文件功能说明：
// 本文件演示了如何自定义一个 Agent（代理），实现 eino ADK 的 Agent 接口。
// 自定义 Agent 可以通过实现 Name、Description 和 Run 三个方法，
// 来完全控制代理的行为逻辑。
//
// MyAgent 是一个示例自定义代理，它在运行时直接返回一条 "hello world" 消息，
// 而不依赖任何外部 AI 模型，展示了自定义代理的基本结构。
//
// 关键概念：
// - Agent 接口: eino ADK 中代理的统一接口，包含 Name、Description、Run 方法
// - AsyncIterator: 异步迭代器，用于流式传递代理事件
// - AgentEvent: 代理执行过程中产生的事件，包含输出或错误信息
// - AgentOutput: 代理输出的不同类型（消息、多模块输出等）
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/schema: 消息定义

package custom

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// MyAgent 是一个自定义 Agent 结构体。
// 它实现了 eino ADK 的 Agent 接口，但没有任何内部状态。
// 该结构体作为自定义代理的最小实现示例，展示了如何从零开始构建一个代理。
//
// 示例中的 MyAgent 不依赖任何模型或工具，直接在 Run 方法中返回固定的消息，
// 用于演示如何实现 Agent 接口的基本结构。
type MyAgent struct{}

// Name 方法返回代理的名称。
// 该名称用于标识代理，在系统内部作为代理的唯一标识符。
//
// 参数：
//   - ctx: 上下文，用于传递请求级别的信息（如超时、取消等）
//
// 返回值：
//   - string: 代理的名称，此处固定返回 "MyAgent"
func (m *MyAgent) Name(ctx context.Context) string {
	return "MyAgent"
}

// Description 方法返回代理的描述信息。
// 该描述用于向用户或其他代理说明此代理的功能和用途，
// 在注册、路由和用户界面展示时使用。
//
// 参数：
//   - ctx: 上下文，用于传递请求级别的信息
//
// 返回值：
//   - string: 代理的描述，此处固定返回 "Description"
func (m *MyAgent) Description(ctx context.Context) string {
	return "Description"
}

// Run 方法执行代理的核心逻辑。
// 该方法返回一个异步迭代器，通过迭代器可以流式地接收代理产生的事件。
// 每个事件可以是输出消息、错误信息或其他类型的 AgentOutput。
//
// 参数：
//   - ctx: 上下文，用于传递请求级别的信息和取消信号
//   - input: 代理的输入数据，包含用户消息和状态信息
//   - options: 可选的运行选项，用于配置代理的执行方式（如流式设置、工具配置等）
//
// 返回值：
//   - *adk.AsyncIterator[*adk.AgentEvent]: 异步事件迭代器，用于消费代理产生的事件流
//
// 实现细节：
// 1. 创建异步迭代器对（iter 用于消费者读取，gen 用于生产者发送）
// 2. 在独立的 goroutine 中执行代理逻辑
// 3. 使用 defer 进行错误恢复和迭代器关闭
// 4. 通过 gen.Send 发送代理事件（输出或错误）
func (m *MyAgent) Run(ctx context.Context, input *adk.AgentInput, options ...adk.AgentRunOption) *adk.AsyncIterator[*adk.AgentEvent] {
	// 创建异步迭代器对
	// iter 用于消费者（调用方）读取事件
	// gen 用于生产者（本函数）发送事件
	iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()

	// 在独立的 goroutine 中执行代理逻辑
	// 这样可以让调用方立即获得迭代器，并通过迭代器异步获取结果
	go func() {
		// 使用 defer 确保在函数结束时正确清理资源
		defer func() {
			// 捕获 goroutine 中的 panic，避免程序崩溃
			e := recover()
			if e != nil {
				// 将 panic 转换为错误事件发送给消费者
				gen.Send(&adk.AgentEvent{
					Err: fmt.Errorf("recover from panic: %v", e),
				})
			}
			// 关闭迭代器，通知消费者事件流结束
			gen.Close()
		}()

		// 代理的核心执行代码
		// 此处是自定义代理的入口，可以在这里调用模型、工具或其他逻辑
		// 在本示例中，直接发送一条固定的消息作为输出
		gen.Send(&adk.AgentEvent{
			Output: &adk.AgentOutput{
				// 消息类型的输出
				MessageOutput: &adk.MessageVariant{
					IsStreaming: false, // 非流式输出
					// 创建一条助手消息
					Message: &schema.Message{
						Role:    schema.Assistant, // 消息角色为助手
						Content: "hello world",    // 消息内容
					},
					// 事件中的消息角色标记
					Role: schema.Assistant,
				},
			},
		})
	}()

	// 返回异步迭代器给调用方
	return iter
}
