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

// Package abtest 提供了一个支持 A/B 测试的聊天模型路由器。
// 该路由器实现了 model.BaseChatModel 接口，可以在运行时根据路由策略
// 动态选择不同的底层模型进行调用。
//
// 核心功能：
//   - 动态路由：通过用户提供的 ModelRouter 函数在运行时选择模型
//   - 工具调用支持：通过 WithTools 方法配置工具信息，如果选中的模型支持 ToolCallingChatModel 则自动应用
//   - 回调集成：自动管理回调的 OnStart/OnEnd/OnError 事件
//   - 流式支持：同时支持 Generate（同步）和 Stream（流式）两种调用方式
package abtest

import (
	"context"
	"errors"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// ModelRouter 是模型路由函数类型，用于在运行时动态选择聊天模型。
// 参数：
//   - ctx：上下文对象，用于传递请求级信息
//   - input：输入的消息列表
//   - opts：可选的模型配置参数
//
// 返回值：
//   - string：选中的模型名称，用于回调日志记录
//   - model.BaseChatModel：选中的基础聊天模型实例
//   - err：错误信息
type ModelRouter func(ctx context.Context, input []*schema.Message, opts ...model.Option) (string, model.BaseChatModel, error)

// ABRouterChatModel is a dynamic router over chat models that implements ToolCallingChatModel.
//
// Behavior:
//   - Routing: delegates the choice to a user-provided ModelRouter which returns (modelName, BaseChatModel).
//   - RunInfo naming: uses the returned modelName when calling callbacks.EnsureRunInfo so callbacks can log the chosen model.
//   - Tools: stores tool infos via WithTools and applies them lazily if the chosen model supports ToolCallingChatModel.
//   - Callbacks: if the chosen model exposes components.Checker and IsCallbacksEnabled()==true, delegates directly;
//     otherwise injects OnStart/OnEnd/OnError around Generate/Stream.
//   - IsCallbacksEnabled: returns true to indicate this wrapper already coordinates callback triggering.
//
// Typical usage:
//
//	router := NewABRouterChatModel(func(ctx, msgs, opts...) (string, model.BaseChatModel, error) {
//	    return "openai", openaiModel, nil
//	})
//	router = router.WithTools(toolInfos) // optional
//	msg, _ := router.Generate(ctx, input)
//
// ABRouterChatModel 是一个动态路由器，封装了多个聊天模型，实现了 ToolCallingChatModel 接口。
//
// 路由行为：
//   - 路由选择：通过用户提供的 ModelRouter 函数在运行时选择目标模型
//   - 回调命名：使用路由器返回的 modelName 调用 callbacks.EnsureRunInfo，确保回调日志正确记录
//   - 工具配置：通过 WithTools 方法存储工具信息，如果选中的模型支持 ToolCallingChatModel 则懒加载应用
//   - 回调管理：如果选中的模型实现了 components.Checker 接口且启用了回调，直接委托调用；
//     否则手动注入 OnStart/OnEnd/OnError 回调
//   - IsCallbacksEnabled：返回 true，表示此包装器已协调回调触发
//
// 典型用法：
//
//	router := NewABRouterChatModel(func(ctx, msgs, opts...) (string, model.BaseChatModel, error) {
//	    return "openai", openaiModel, nil
//	})
//	router = router.WithTools(toolInfos) // 可选：配置工具信息
//	msg, _ := router.Generate(ctx, input)
type ABRouterChatModel struct {
	router ModelRouter        // 模型路由函数，决定调用哪个底层模型
	tools  []*schema.ToolInfo // 工具信息列表，用于工具调用场景
}

// NewABRouterChatModel 创建一个新的 ABRouterChatModel 实例。
// 参数：
//   - router：模型路由函数，用于在运行时动态选择聊天模型
//
// 返回值：
//   - *ABRouterChatModel：创建的路由器实例
func NewABRouterChatModel(router ModelRouter) *ABRouterChatModel {
	return &ABRouterChatModel{router: router}
}

// WithTools 为路由器配置工具信息，返回一个新的 ABRouterChatModel 实例。
// 如果选中的底层模型实现了 ToolCallingChatModel 接口，工具信息会被自动应用。
// 参数：
//   - tools：工具信息列表
//
// 返回值：
//   - model.ToolCallingChatModel：配置了工具信息的新路由器实例
//   - err：错误信息（当前实现始终返回 nil）
func (a *ABRouterChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return &ABRouterChatModel{router: a.router, tools: tools}, nil
}

// pickModel 根据路由函数选择目标模型。
// 选择流程：
//  1. 调用路由函数获取选中的模型名称和实例
//  2. 如果选中的模型支持 ToolCallingChatModel 且已配置工具信息，则应用工具信息
//
// 参数：
//   - ctx：上下文对象
//   - input：输入的消息列表
//   - opts：可选的模型配置参数
//
// 返回值：
//   - string：选中的模型名称
//   - model.BaseChatModel：选中的模型实例（已应用工具信息）
//   - err：错误信息
func (a *ABRouterChatModel) pickModel(ctx context.Context, input []*schema.Message, opts ...model.Option) (string, model.BaseChatModel, error) {
	// 检查路由函数是否存在
	if a.router == nil {
		return "", nil, errors.New("no router")
	}
	// 调用路由函数选择模型
	name, base, err := a.router(ctx, input, opts...)
	if err != nil || base == nil {
		return "", nil, err
	}
	// 如果选中的模型支持工具调用且已配置工具信息，则应用工具信息
	if tcm, ok := base.(model.ToolCallingChatModel); ok && len(a.tools) > 0 {
		nTcm, wErr := tcm.WithTools(a.tools)
		if wErr != nil {
			return "", nil, wErr
		}
		base = nTcm
	}
	return name, base, nil
}

// Generate 执行同步的模型调用，返回完整的模型响应。
// 执行流程：
//  1. 通过 pickModel 选择目标模型并应用工具信息
//  2. 设置回调上下文，使用选中的模型名称
//  3. 检查模型是否支持回调，如果支持则直接委托；否则手动管理回调生命周期
//
// 参数：
//   - ctx：上下文对象
//   - input：输入的消息列表
//   - opts：可选的模型配置参数
//
// 返回值：
//   - *schema.Message：模型生成的消息响应
//   - err：错误信息
func (a *ABRouterChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	// 步骤 1：选择目标模型
	name, base, err := a.pickModel(ctx, input, opts...)
	if err != nil || base == nil {
		if err == nil {
			err = errors.New("router returned nil model")
		}
		callbacks.OnError(ctx, err)
		return nil, err
	}
	// 步骤 2：设置回调上下文，使用选中的模型名称
	ctx = callbacks.ReuseHandlers(ctx, &callbacks.RunInfo{Name: name, Component: components.ComponentOfChatModel})
	// 步骤 3：如果模型支持回调，直接委托调用
	if ch, ok := base.(components.Checker); ok && ch.IsCallbacksEnabled() {
		return base.Generate(ctx, input, opts...)
	}
	// 步骤 4：手动管理回调生命周期 - OnStart
	nCtx := callbacks.OnStart(ctx, &model.CallbackInput{Messages: input})
	// 步骤 5：执行模型调用
	out, err := base.Generate(nCtx, input, opts...)
	if err != nil {
		// 调用失败，触发 OnError 回调
		callbacks.OnError(nCtx, err)
		return nil, err
	}
	// 步骤 6：调用成功，触发 OnEnd 回调
	callbacks.OnEnd(nCtx, &model.CallbackOutput{Message: out})
	return out, nil
}

// Stream 执行流式的模型调用，返回 StreamReader 供逐块读取响应。
// 执行流程与 Generate 类似，但使用流式处理：
//  1. 通过 pickModel 选择目标模型并应用工具信息
//  2. 设置回调上下文
//  3. 如果模型支持回调，直接委托；否则手动管理回调和流式输出
//
// 参数：
//   - ctx：上下文对象
//   - input：输入的消息列表
//   - opts：可选的模型配置参数
//
// 返回值：
//   - *schema.StreamReader[*schema.Message]：流式消息读取器
//   - err：错误信息
func (a *ABRouterChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	// 步骤 1：选择目标模型
	name, base, err := a.pickModel(ctx, input, opts...)
	if err != nil || base == nil {
		if err == nil {
			err = errors.New("router returned nil model")
		}
		callbacks.OnError(ctx, err)
		return nil, err
	}
	// 步骤 2：设置回调上下文
	ctx = callbacks.ReuseHandlers(ctx, &callbacks.RunInfo{Name: name, Component: components.ComponentOfChatModel})
	// 步骤 3：如果模型支持回调，直接委托调用
	if ch, ok := base.(components.Checker); ok && ch.IsCallbacksEnabled() {
		return base.Stream(ctx, input, opts...)
	}
	// 步骤 4：手动管理回调 - OnStart
	nCtx := callbacks.OnStart(ctx, &model.CallbackInput{Messages: input})
	// 步骤 5：执行流式模型调用
	sr, err := base.Stream(nCtx, input, opts...)
	if err != nil {
		callbacks.OnError(nCtx, err)
		return nil, err
	}
	// 步骤 6：将流式输出包装为回调输出格式，通过 OnEndWithStreamOutput 触发回调
	out := schema.StreamReaderWithConvert(sr, func(m *schema.Message) (*model.CallbackOutput, error) {
		return &model.CallbackOutput{Message: m}, nil
	})
	_, out = callbacks.OnEndWithStreamOutput(nCtx, out)
	// 步骤 7：将回调输出格式转换回消息流格式
	back := schema.StreamReaderWithConvert(out, func(o *model.CallbackOutput) (*schema.Message, error) {
		return o.Message, nil
	})
	return back, nil
}

// IsCallbacksEnabled 返回 true，表示此路由器已启用回调功能。
// 这告诉 Eino 框架不要重复触发回调，因为路由器内部已经管理了回调生命周期。
func (a *ABRouterChatModel) IsCallbacksEnabled() bool { return true }
