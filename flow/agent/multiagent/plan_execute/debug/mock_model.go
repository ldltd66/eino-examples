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

// Package debug 提供调试多智能体时使用的辅助能力：
//
//   - ChatModelDebugDecorator：包装 ChatModel，在开启 debug 模式时跳过真实模型调用，
//     直接返回预设的 Mock 输出。方便在不消耗真实 API 调用的前提下调试图逻辑
//   - WithDebugOutput：开启 debug 模式并设置要返回的 Mock 消息
//   - PlannerOutput：预置的一份 planner Mock 输出（模拟一份完整的"初始计划"）
//
// 用法示例（见 main.go 顶部被注释掉的代码）：
//
//	agent.WithComposeOptions(compose.WithChatModelOption(debug.WithDebugOutput(
//	    schema.AssistantMessage(debug.PlannerOutput, nil))).DesignateNode(nodeKeyPlanner)),
package debug

import (
	"context"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// options 是 ChatModelDebugDecorator 的扩展参数。
// 字段说明:
//   - debugMode: 是否开启 debug（Mock）模式
//   - debugOutput: debug 模式下要返回的预设消息
type options struct {
	debugMode   bool
	debugOutput *schema.Message
}

// WithDebugOutput 构造一个 model.Option，开启 debug 模式并指定要返回的 Mock 消息。
// 参数:
//   - output: debug 模式下模型要返回的预设消息
//
// 返回值: 可传给 compose.WithChatModelOption 的模型参数
func WithDebugOutput(output *schema.Message) model.Option {
	return model.WrapImplSpecificOptFn(func(opts *options) {
		opts.debugMode = true
		opts.debugOutput = output
	})
}

// ChatModelDebugDecorator 给内部的 ChatModel 提供单次 Mock 输出的能力.
// 包装内部 ChatModel，当调用携带 WithDebugOutput 选项时，跳过真实模型，
// 直接返回预设的 Mock 消息（同时保持回调切面不中断）。
type ChatModelDebugDecorator struct {
	Model model.ToolCallingChatModel
}

// Generate 实现模型调用接口。debug 模式下直接返回预设消息，
// 否则透传给内部模型。返回 Mock 消息时若开启了回调，也会发出对应的 OnStart/OnEnd 回调。
func (c *ChatModelDebugDecorator) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	// 解析扩展参数，判断是否处于 debug 模式
	option := model.GetImplSpecificOptions(&options{}, opts...)
	if option.debugMode {
		if c.IsCallbacksEnabled() {
			// 发出开始/结束回调，保持回调链路一致
			ctx = callbacks.OnStart(ctx, &model.CallbackInput{
				Messages: input,
			})
			callbacks.OnEnd(ctx, &model.CallbackOutput{
				Message: option.debugOutput,
			})
		}
		return option.debugOutput, nil
	}

	return c.Model.Generate(ctx, input, opts...)
}

// Stream 实现流式模型调用接口。debug 模式下将预设消息作为单元素流返回，
// 否则透传给内部模型。
func (c *ChatModelDebugDecorator) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	option := model.GetImplSpecificOptions(&options{}, opts...)
	if option.debugMode {
		callbackEnabled := c.IsCallbacksEnabled()
		if callbackEnabled {
			ctx = callbacks.OnStart(ctx, &model.CallbackInput{
				Messages: input,
			})
		}
		// 构造仅包含一条预设消息的流
		sr, sw := schema.Pipe[*schema.Message](0)
		go func() {
			defer sw.Close()
			sw.Send(option.debugOutput, nil)
		}()

		// 将消息流转换为回调输出流，经历 EndWithStreamOutput 回调后再转回消息流
		if callbackEnabled {
			outStream := schema.StreamReaderWithConvert(sr, func(m *schema.Message) (*model.CallbackOutput, error) {
				return &model.CallbackOutput{
					Message: m,
				}, nil
			})
			_, outStream = callbacks.OnEndWithStreamOutput(ctx, outStream)
			sr = schema.StreamReaderWithConvert(outStream, func(o *model.CallbackOutput) (*schema.Message, error) {
				return o.Message, nil
			})
		}

		return sr, nil
	}
	return c.Model.Stream(ctx, input, opts...)
}

// WithTools 实现工具绑定接口，将内部模型的 WithTools 结果重新包装为新的装饰器。
func (c *ChatModelDebugDecorator) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m, err := c.Model.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &ChatModelDebugDecorator{Model: m}, nil
}

// IsCallbacksEnabled 透出内部的 ChatModel 是否已埋入了回调切面.
func (c *ChatModelDebugDecorator) IsCallbacksEnabled() bool {
	checker, ok := c.Model.(components.Checker)
	if ok {
		return checker.IsCallbacksEnabled()
	}

	return false
}
