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

// Package batch 提供了 BatchNode 实现，用于通过 Graph 或 Workflow
// 批量处理多个输入，支持可配置的并发度和中断/恢复机制。
//
// 核心特性：
//   - 泛型批量处理：接受 []I 输入，返回 []O 输出
//   - 可配置并发度：顺序执行（MaxConcurrency=0）或并发执行（MaxConcurrency>0）
//   - 中断处理：通过 CompositeInterrupt 收集子任务的中断信息
//   - 恢复支持：恢复之前的状态，仅重新执行被中断的任务
//   - 回调支持：实现 Typer 和 Checker 接口，支持 callbacks 机制
package batch

import (
	"context"

	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

func init() {
	// 注册 NodeInterruptState 的序列化名称，用于 checkpoint 的保存和恢复。
	// 这是 compose 中断恢复机制的要求：所有需要持久化的状态类型都必须先注册。
	schema.RegisterName[*NodeInterruptState]("batch.NodeInterruptState")
}

// ComponentOfBatchNode 是 BatchNode 在回调系统中的组件类型标识符。
// 用于 callbacks.EnsureRunInfo 在回调链中识别 Batch 组件。
const ComponentOfBatchNode components.Component = "Batch"

// AddressSegmentBatchProcess 是批量处理的地址段类型。
// 用于 compose.AppendAddressSegment 为每个子任务创建唯一地址，
// 从而生成正确的中断 ID（例如 "batch_process:0"、"batch_process:1"）。
const AddressSegmentBatchProcess compose.AddressSegmentType = "batch_process"

// Compilable 表示可以被编译为 Runnable 的 Graph 或 Workflow。
// compose.Graph 和 compose.Workflow 都实现了此接口。
type Compilable[I, O any] interface {
	Compile(ctx context.Context, opts ...compose.GraphCompileOption) (compose.Runnable[I, O], error)
}

// NodeConfig 是创建 BatchNode 的配置结构体。
type NodeConfig[I, O any] struct {
	// Name 节点名称，用于回调和日志。如果为空则默认为 "Node"。
	Name string

	// InnerTask 是为每个输入项执行的 Graph 或 Workflow。
	// 必须实现 Compilable[I, O] 接口。
	InnerTask Compilable[I, O]

	// MaxConcurrency 控制并行执行策略：
	//   - 0：顺序处理（一次只执行一个任务）
	//   - >0：并发处理，最多同时运行该数量的并行任务
	//         第一个任务在主协程执行，其余在新协程中运行
	MaxConcurrency int

	// InnerCompileOptions 在每次调用 InnerTask.Compile() 时传入的编译选项。
	// 用于设置编译时参数，如 WithGraphName、WithCheckPointStore 等。
	InnerCompileOptions []compose.GraphCompileOption
}

// NodeInterruptState 存储批量节点在中断发生时的状态。
// 此状态通过 CompositeInterrupt 持久化，并在恢复时还原。
type NodeInterruptState struct {
	// OriginalInputs 存储所有原始输入项（序列化为 []any 类型）。
	// 因为恢复调用时 inputs 参数为 nil，所以需要在此处保存原始输入。
	OriginalInputs []any

	// CompletedResults 映射索引到已完成任务的结果。
	// 这些结果在恢复时直接使用，无需重新执行任务。
	CompletedResults map[int]any

	// InterruptedIndices 记录哪些任务索引被中断了。
	// 恢复时只有这些任务会被重新执行。
	InterruptedIndices []int

	// TotalCount 是输入项的总数。
	// 用于在恢复时正确分配输出切片的大小。
	TotalCount int
}

// CallbackInput 是在批量处理开始时传递给 callbacks.OnStart 的回调输入。
type CallbackInput[I any] struct {
	Inputs         []I // 所有待处理的输入项
	MaxConcurrency int // 配置的并发度限制
}

// CallbackOutput 是在批量处理完成时传递给 callbacks.OnEnd 的回调输出。
type CallbackOutput[O any] struct {
	Outputs []O // 所有输出结果
}
