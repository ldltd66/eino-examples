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

// Package dynamic 实现了"动态修改大模型参数"能力所需的辅助类型。
//
// 核心机制：
// 1. State 结构体保存在父图的本地状态中，跨 ReAct 循环的所有迭代持久存在
// 2. OptionFunc 是一个回调函数，在每次大模型调用前被触发
// 3. 回调函数读取 State 中的迭代信息，动态生成模型参数
package dynamic

import (
	"context"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// State holds the iteration state that persists across ReAct loop iterations.
// It is stored in the parent graph's local state and accessed via compose.ProcessState.
// State 保存跨 ReAct 迭代持久化的迭代状态。
// 它存储在父图的本地状态中，通过 compose.ProcessState 访问。
type State struct {
	// Iteration is the current iteration number (0-indexed).
	// It is incremented after each ChatModel.Generate() call.
	// Iteration 是当前迭代次数（从 0 开始计数），每次大模型调用后自增。
	Iteration int

	// LastToolCalls stores the tool calls from the previous iteration.
	// This can be used to make decisions based on what tools were called.
	// LastToolCalls 记录上一轮迭代产生的工具调用，可用于基于"调用了哪些工具"做决策。
	LastToolCalls []*schema.ToolCall

	// CustomData allows storing arbitrary data for custom decision logic.
	// CustomData 允许存储任意的自定义数据，供自定义决策逻辑使用。
	CustomData map[string]any
}

func init() {
	// Register the State type for serialization support in compose graphs.
	// 在 init 中注册 State 类型，使其支持在 compose 图中参与序列化。
	schema.RegisterName[State]("DynamicOptionState")
}

// NewState creates a new State with default values.
// NewState 创建一个默认状态的 State 实例。
// 返回值: 初始化好的状态（迭代次数为 0，CustomData 为空 map）
func NewState() *State {
	return &State{
		Iteration:  0,
		CustomData: make(map[string]any),
	}
}

// OptionFunc is the function signature for dynamic option generation.
// It is called before each ChatModel.Generate() call and returns options
// to be merged with any static options passed to the agent.
//
// Parameters:
//   - ctx: The context from the current request
//   - input: The input messages being sent to the ChatModel
//   - state: The current iteration state (can be modified)
//
// Returns:
//   - A slice of model.Option to be applied to this ChatModel call
//
// OptionFunc 是动态参数生成函数的签名。
// 它在每次 ChatModel.Generate() 调用前被触发，返回需要合并到本次调用中的参数。
// 参数:
//   - ctx: 当前请求的上下文
//   - input: 将要发送给 ChatModel 的输入消息
//   - state: 当前迭代状态（可以被修改）
//
// 返回值:
//   - 一批要应用到本次 ChatModel 调用的参数
type OptionFunc func(ctx context.Context, input []*schema.Message, state *State) []model.Option
