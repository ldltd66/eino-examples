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

// 本文件实现了 BatchNode 的核心处理逻辑。
//
// BatchNode 是一个批量处理器，它将输入切片中的每个元素
// 逐一（或并发地）传递给内部的 Graph/Workflow 进行处理，
// 最终返回所有结果的切片。
//
// 核心流程：
//  1. 检查是否为中断恢复调用（通过 compose.GetInterruptState）
//  2. 如果是恢复：从 NodeInterruptState 中还原输入和已完成结果
//  3. 如果是首次运行：处理全部输入
//  4. 编译内部任务（Graph/Workflow）
//  5. 根据 maxConcurrency 配置，顺序或并发地执行子任务
//  6. 收集结果，区分正常错误和中断错误
//  7. 如果有中断，通过 CompositeInterrupt 保存状态以便后续恢复
package batch

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
)

// Node 是批量处理器，为每个输入项运行一个 Graph/Workflow。
// 支持可配置的并发度、中断/恢复和回调。
//
// 泛型参数：
//   - I：每个输入项的类型
//   - O：每个输出项的类型
type Node[I, O any] struct {
	name                string                       // 节点名称，用于回调和日志
	innerTask           Compilable[I, O]             // 内部任务（Graph 或 Workflow）
	maxConcurrency      int                          // 最大并发数
	innerCompileOptions []compose.GraphCompileOption // 内部任务的编译选项
}

// NewBatchNode 创建一个新的批量处理节点。
//
// 参数：
//   - config：批量节点的配置，包含名称、内部任务、并发度等
//
// 返回：初始化好的 Node 实例指针
//
// 使用示例：
//
//	batchNode := batch.NewBatchNode(&batch.NodeConfig[Request, Response]{
//	    Name:           "MyBatchProcessor",
//	    InnerTask:      myWorkflow,
//	    MaxConcurrency: 5,
//	})
func NewBatchNode[I, O any](config *NodeConfig[I, O]) *Node[I, O] {
	name := config.Name
	if name == "" {
		name = "Node"
	}
	return &Node[I, O]{
		name:                name,
		innerTask:           config.InnerTask,
		maxConcurrency:      config.MaxConcurrency,
		innerCompileOptions: config.InnerCompileOptions,
	}
}

// GetType 返回节点名称，用于回调系统中识别组件。
// 实现 components.Typer 接口。
func (b *Node[I, O]) GetType() string {
	return b.name
}

// IsCallbacksEnabled 始终返回 true，启用回调支持。
// 实现 components.Checker 接口。
func (b *Node[I, O]) IsCallbacksEnabled() bool {
	return true
}

// Invoke 处理所有输入并通过内部任务返回结果。
// 负责处理并发、错误和中断逻辑。
//
// 参数：
//   - ctx：用于取消和截止时间的上下文
//   - inputs：待处理的输入项切片
//   - opts：可选的批量选项（如 WithInnerOptions）
//
// 返回：
//   - []O：与输入顺序对应的输出结果切片
//   - error：第一个普通错误，或者 CompositeInterrupt（如果有任务被中断）
func (b *Node[I, O]) Invoke(ctx context.Context, inputs []I, opts ...Option) ([]O, error) {
	batchOpts := applyBatchOptions(opts...)

	// 设置批量级别的回调上下文
	// EnsureRunInfo 将组件名称和类型写入上下文，供后续回调使用
	ctx = callbacks.EnsureRunInfo(ctx, b.name, ComponentOfBatchNode)
	// OnStart 触发批量处理开始的回调
	ctx = callbacks.OnStart(ctx, &CallbackInput[I]{
		Inputs:         inputs,
		MaxConcurrency: b.maxConcurrency,
	})

	outputs, err := b.invoke(ctx, inputs, batchOpts)
	if err != nil {
		callbacks.OnError(ctx, err)
		return nil, err
	}

	// OnEnd 触发批量处理完成的回调
	callbacks.OnEnd(ctx, &CallbackOutput[O]{Outputs: outputs})
	return outputs, nil
}

// invoke 是批量处理的内部实现。
// 包含完整的中断恢复逻辑、并发控制和结果收集。
func (b *Node[I, O]) invoke(ctx context.Context, inputs []I, batchOpts *options) ([]O, error) {
	// ========== 步骤1：检查是否为中断恢复调用 ==========
	// GetInterruptState 从上下文中提取之前中断时保存的状态
	wasInterrupted, hasState, prevState := compose.GetInterruptState[*NodeInterruptState](ctx)

	var store *batchBridgeStore // checkpoint 存储
	var indicesToProcess []int  // 需要处理的输入索引列表
	var effectiveInputs []I     // 实际有效的输入数据

	if wasInterrupted && hasState && prevState != nil {
		// ========== 恢复路径：从之前的中断状态还原 ==========
		// 使用全新的 store（不恢复 checkpoint 数据，避免输入问题）
		store = newBatchBridgeStore()
		indicesToProcess = prevState.InterruptedIndices

		// 从中断状态恢复原始输入
		// 恢复调用时 inputs 参数为 nil，因此需要从状态中还原
		effectiveInputs = make([]I, prevState.TotalCount)
		for i, v := range prevState.OriginalInputs {
			if typedInput, ok := v.(I); ok {
				effectiveInputs[i] = typedInput
			}
		}
	} else {
		// ========== 首次运行路径：处理所有输入 ==========
		store = newBatchBridgeStore()
		effectiveInputs = inputs
		indicesToProcess = make([]int, len(inputs))
		for i := range inputs {
			indicesToProcess[i] = i
		}
	}

	// 分配输出切片，大小与输入总数相同
	outputs := make([]O, len(effectiveInputs))

	// 恢复之前已完成的结果（如果是恢复调用）
	if wasInterrupted && hasState && prevState != nil {
		for idx, result := range prevState.CompletedResults {
			if idx < len(outputs) {
				if typedResult, ok := result.(O); ok {
					outputs[idx] = typedResult
				}
			}
		}
	}

	// ========== 步骤2：编译内部任务 ==========
	// 将内部的 Graph/Workflow 编译为可执行的 Runnable
	// 传入 checkpoint store 和用户配置的编译选项
	compileOpts := append([]compose.GraphCompileOption{
		compose.WithCheckPointStore(store),
	}, b.innerCompileOptions...)

	runner, err := b.innerTask.Compile(ctx, compileOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to compile inner task: %w", err)
	}

	// 如果没有需要处理的任务（全部在之前已完成），直接返回
	if len(indicesToProcess) == 0 {
		return outputs, nil
	}

	// ========== 步骤3：并发执行子任务 ==========
	// taskResult 用于从协程中收集子任务的执行结果
	type taskResult struct {
		index  int   // 任务在输入切片中的索引
		output O     // 任务的输出结果
		err    error // 任务执行的错误（可能是普通错误或中断错误）
	}

	resultCh := make(chan taskResult, len(indicesToProcess)) // 结果通道，缓冲大小等于任务数
	var wg sync.WaitGroup                                    // 等待所有任务完成

	// runTask 执行单个子任务
	// 为每个子任务创建带有唯一地址段的子上下文，
	// 这样中断 ID 就能正确区分不同子任务（如 "batch_process:0"）
	runTask := func(index int, input I) {
		defer wg.Done()

		// 创建子上下文，附加唯一的地址段标识
		subCtx := compose.AppendAddressSegment(ctx, AddressSegmentBatchProcess, strconv.Itoa(index))

		// 组合 checkpoint ID 和用户提供的内部选项
		invokeOpts := append([]compose.Option{
			compose.WithCheckPointID(makeBatchCheckpointID(index)),
		}, batchOpts.innerOptions...)

		output, taskErr := runner.Invoke(subCtx, input, invokeOpts...)
		resultCh <- taskResult{index: index, output: output, err: taskErr}
	}

	// 根据并发设置执行任务
	if b.maxConcurrency == 0 {
		// 顺序执行：一次只运行一个任务
		for _, idx := range indicesToProcess {
			wg.Add(1)
			runTask(idx, effectiveInputs[idx])
		}
	} else {
		// 并发执行：使用信号量控制并行度
		sem := make(chan struct{}, b.maxConcurrency)

		for i, idx := range indicesToProcess {
			wg.Add(1)
			if i == 0 {
				// 第一个任务在主协程执行（优化：避免额外的协程开销）
				runTask(idx, effectiveInputs[idx])
			} else {
				// 后续任务在新协程中执行，通过信号量控制并发数
				go func(index int, input I) {
					sem <- struct{}{}        // 获取信号量槽位
					defer func() { <-sem }() // 释放信号量槽位
					runTask(index, input)
				}(idx, effectiveInputs[idx])
			}
		}
	}

	// 在所有任务完成后关闭结果通道
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	// ========== 步骤4：收集和分类结果 ==========
	var normalErr error                   // 第一个普通错误
	var interruptErrs []error             // 所有中断错误
	completedResults := make(map[int]any) // 已完成任务的结果映射
	interruptedIndices := make([]int, 0)  // 被中断的任务索引列表

	for result := range resultCh {
		if result.err != nil {
			// 检查是否为中断错误
			if _, ok := compose.ExtractInterruptInfo(result.err); ok {
				// 中断错误：收集起来，后续通过 CompositeInterrupt 打包
				interruptErrs = append(interruptErrs, result.err)
				interruptedIndices = append(interruptedIndices, result.index)
			} else if normalErr == nil {
				// 普通错误：只保留第一个
				normalErr = fmt.Errorf("task %d failed: %w", result.index, result.err)
			}
		} else {
			// 成功：存储结果
			outputs[result.index] = result.output
			completedResults[result.index] = result.output
		}
	}

	// 如果有普通错误，直接返回（不进行中断处理）
	if normalErr != nil {
		return nil, normalErr
	}

	// ========== 步骤5：打包中断信息 ==========
	if len(interruptErrs) > 0 {
		// 将原始输入序列化为 []any（恢复调用时 inputs 参数为 nil）
		originalInputs := make([]any, len(effectiveInputs))
		for i, v := range effectiveInputs {
			originalInputs[i] = v
		}
		state := &NodeInterruptState{
			OriginalInputs:     originalInputs,       // 保存原始输入以便恢复
			CompletedResults:   completedResults,     // 保存已完成的结果
			InterruptedIndices: interruptedIndices,   // 记录哪些任务被中断
			TotalCount:         len(effectiveInputs), // 输入总数
		}
		// CompositeInterrupt 将所有中断错误和状态打包，
		// 外层可以通过 ExtractInterruptInfo 提取并恢复
		return nil, compose.CompositeInterrupt(ctx, nil, state, interruptErrs...)
	}

	return outputs, nil
}
