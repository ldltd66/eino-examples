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

package dynamic

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// ChatModel wraps a BaseChatModel and enables dynamic option modification.
//
// 工作流程（每次 Generate() 或 Stream() 调用前）：
// 1. 通过 compose.ProcessState 从父图读取当前的迭代状态（state）
// 2. 调用 GetOptionFunc，根据当前状态生成动态模型参数
// 3. 递增迭代计数器 state.Iteration
// 4. 将动态参数与静态参数合并（动态参数优先），再调用内部模型
//
// ChatModel 是对 model.BaseChatModel 的包装，目标就是在不修改 ReAct Agent 内部
// 逻辑的前提下，在每次大模型调用前动态调整模型参数（如开关思考模式、控制工具选择等）。
type ChatModel struct {
	// Model is the underlying ChatModel to wrap
	// Model 是被包装的内部模型（例如 ARK / OpenAI 的聊天模型）
	Model model.BaseChatModel

	// GetOptionFunc is called before each Generate()/Stream() call to get dynamic options
	// GetOptionFunc 是每次 Generate()/Stream() 调用前被触发的动态参数生成回调，
	// 它根据当前状态返回需要应用到本次调用的参数
	GetOptionFunc OptionFunc
}

// Generate implements model.BaseChatModel.
// It reads state, calls GetOptionFunc, increments iteration, and delegates to the inner model.
// Generate 实现 model.BaseChatModel 接口。
// 处理流程：读取父图状态 -> 生成动态参数 -> 递增迭代次数 -> 合并参数后委托内部模型执行。
// 参数:
//   - ctx: 上下文
//   - input: 输入消息
//   - opts: 调用方传入的静态参数
//
// 返回值:
//   - *schema.Message: 模型回复的消息（可能带工具调用）
//   - error: 调用失败时返回错误
func (d *ChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	var dynamicOpts []model.Option

	// Access the parent graph's state via compose.ProcessState.
	// This is the key mechanism that allows state to persist across ReAct loop iterations.
	// We are accessing parent graph's state here. Require eino version v0.7.11+
	// 通过 compose.ProcessState 访问父图的本地状态，这是让状态跨 ReAct 迭代持久化的关键机制。
	// 需要 eino v0.7.11+ 版本才支持从子组件访问父图状态。
	err := compose.ProcessState[*State](ctx, func(_ context.Context, state *State) error {
		// Small delay to ensure log ordering (optional, for demo purposes)
		time.Sleep(100 * time.Millisecond)

		fmt.Printf("\n==================== Iteration %d ====================\n", state.Iteration)

		// Get dynamic options based on current state
		dynamicOpts = d.GetOptionFunc(ctx, input, state)

		// Increment iteration for next call
		state.Iteration++
		return nil
	})
	if err != nil {
		// If state access fails (e.g., not running in a graph), use no dynamic options
		// 如果状态访问失败（例如模型不在图中运行），则退化为不使用动态参数
		dynamicOpts = nil
	}

	// Merge dynamic options with static options (dynamic options take precedence)
	// 合并动态参数与静态参数：动态参数在前，因此优先级更高（同一个 key 时动态值生效）
	mergedOpts := append(dynamicOpts, opts...)
	resp, err := d.Model.Generate(ctx, input, mergedOpts...)

	// Store tool calls in state for potential use in next iteration's decision
	// 将本轮的模型生成的工具调用保存到状态中，供下一次迭代做决策使用
	if err == nil && resp != nil && len(resp.ToolCalls) > 0 {
		_ = compose.ProcessState[*State](ctx, func(_ context.Context, state *State) error {
			toolCalls := make([]*schema.ToolCall, len(resp.ToolCalls))
			for i := range resp.ToolCalls {
				toolCalls[i] = &resp.ToolCalls[i]
			}
			state.LastToolCalls = toolCalls
			return nil
		})
	}

	return resp, err
}

// Stream implements model.BaseChatModel.
// Same logic as Generate but returns a stream reader.
// Stream 实现 model.BaseChatModel 接口，逻辑与 Generate 一致，区别是返回流式读取器。
// 参数:
//   - ctx: 上下文
//   - input: 输入消息
//   - opts: 调用方传入的静态参数
//
// 返回值:
//   - *schema.StreamReader[*schema.Message]: 消息流读取器
//   - error: 调用失败时返回错误
func (d *ChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	var dynamicOpts []model.Option

	// We are accessing parent graph's state here. Require eino version v0.7.11+
	// 同 Generate：读取父图状态，生成动态参数，递增迭代次数
	err := compose.ProcessState[*State](ctx, func(_ context.Context, state *State) error {
		time.Sleep(100 * time.Millisecond)
		fmt.Printf("\n==================== Iteration %d ====================\n", state.Iteration)
		dynamicOpts = d.GetOptionFunc(ctx, input, state)
		state.Iteration++
		return nil
	})
	if err != nil {
		dynamicOpts = nil
	}

	// 合并动态参数后委托内部模型执行流式调用
	mergedOpts := append(dynamicOpts, opts...)
	return d.Model.Stream(ctx, input, mergedOpts...)
}

// WithTools implements model.ToolCallingChatModel.
// It creates a new ChatModel wrapping the result of the inner model's WithTools.
// WithTools 实现 model.ToolCallingChatModel 接口，返回一个新的 ChatModel，
// 其内部模型是原模型调用 WithTools 后的结果（保留动态参数生成能力）。
// 参数:
//   - tools: 要绑定的工具列表
//
// 返回值:
//   - model.ToolCallingChatModel: 支持工具调用的新模型包装，内部模型不支持工具调用时返回 nil
//   - error: 内部调用失败时返回错误
func (d *ChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	// 判断内部模型是否支持工具调用
	tcm, ok := d.Model.(model.ToolCallingChatModel)
	if !ok {
		return nil, nil
	}
	newModel, err := tcm.WithTools(tools)
	if err != nil {
		return nil, err
	}
	// 用新的模型重建包装，并透传 GetOptionFunc
	return &ChatModel{
		Model:         newModel,
		GetOptionFunc: d.GetOptionFunc,
	}, nil
}

// IsCallbacksEnabled implements components.Checker.
// Delegates to the inner model if it implements Checker.
// IsCallbacksEnabled 实现 components.Checker 接口。
// 内部模型若实现了 Checker 则委托给它，否则返回 false（不支持回调）。
// 返回值: 内部模型是否启用了回调机制
func (d *ChatModel) IsCallbacksEnabled() bool {
	checker, ok := d.Model.(components.Checker)
	if ok {
		return checker.IsCallbacksEnabled()
	}
	return false
}

// GetType returns the type name for this component.
// GetType 返回此组件的类型名称，用于框架的组件标识/序列化。
// 返回值: 组件类型名 "DynamicChatModel"
func (d *ChatModel) GetType() string {
	return "DynamicChatModel"
}

// Compile-time interface checks
// 编译期接口检查：确保 ChatModel 实现了以下接口，防止接口变更导致编译错误。
var (
	_ model.BaseChatModel        = (*ChatModel)(nil)
	_ model.ToolCallingChatModel = (*ChatModel)(nil)
	_ components.Checker         = (*ChatModel)(nil)
)
