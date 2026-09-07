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

// 本文件定义了 BatchNode 的运行时选项（Option 模式）。
// 选项在调用 BatchNode.Invoke() 时传入，用于控制每次批量调用的行为。
// 这些是请求时选项（request-time options），与 NodeConfig 中的编译时选项不同。
package batch

import "github.com/cloudwego/eino/compose"

// options 存储批量调用的运行时配置。
type options struct {
	// innerOptions 是传递给每个内部任务调用的 compose.Option 值列表。
	// 这些选项在每次子任务执行时都会生效。
	// 常用选项：
	//   - compose.WithCallbacks：添加回调用于进度追踪
	//   - compose.WithMaxRunSteps：限制每个任务的最大执行步骤数
	innerOptions []compose.Option
}

// Option 是一个函数类型，用于配置批量调用的选项。
// 遵循 Go 的 Functional Options 模式。
type Option func(*options)

// WithInnerOptions 将 compose.Option 值传递给每个内部任务的调用。
// 适用于请求时的动态选项配置。
//
// 使用示例：
//
//	batchNode.Invoke(ctx, inputs,
//	    batch.WithInnerOptions(
//	        compose.WithCallbacks(progressHandler),
//	    ),
//	)
//
// 参数：
//   - opts：一个或多个 compose.Option 值
//
// 返回：一个 batch.Option 函数
func WithInnerOptions(opts ...compose.Option) Option {
	return func(o *options) {
		o.innerOptions = append(o.innerOptions, opts...)
	}
}

// applyBatchOptions 根据给定的 Option 函数列表创建 options 结构体。
// 遍历所有选项函数并依次应用，返回最终的配置结果。
//
// 参数：
//   - opts：一个或多个 Option 函数
//
// 返回：应用所有选项后的 options 结构体指针
func applyBatchOptions(opts ...Option) *options {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}
