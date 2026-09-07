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
// 本文件实现了将 eino 组合图（Graph）封装为可通过 AI 模型调用的工具（Tool）的机制。
// 它提供了 InvokableGraphTool（普通调用）和 StreamableGraphTool（流式调用）
// 两种类型的图工具，使复杂的图计算流程能够像普通工具一样被代理使用。
//
// 核心能力：
// 1. 将可编译的图（Compilable）转换为符合工具接口的类型
// 2. 支持工具的中断与恢复（状态化中断、检查点持久化）
// 3. 支持图在中断后的状态恢复，继续执行未完成的流程
// 4. 支持流式输出（StreamableGraphTool）
// 5. 通过反射为任意输入类型创建实例（NewInstance）
//
// 中断与恢复机制：
// - 图执行过程中可能产生中断（例如等待用户输入）
// - 中断相关信息（含检查点数据）通过 tool.CompositeInterrupt 传出
// - 对话恢复时，从中断状态中读取检查点数据，重新编译图并恢复执行
//
// 依赖关系：
// - github.com/bytedance/sonic: 高性能 JSON 序列化
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 模式（类型注册）

package graphtool

import (
	"context"
	"fmt"
	"io"
	"reflect"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// Compilable 定义可编译图的接口。
// 任何实现了该接口的类型（如 compose.Graph / compose.Chain 等）
// 都可以被封装为图工具。
//
// 泛型参数：
//   - I: 图的输入类型
//   - O: 图的输出类型
type Compilable[I, O any] interface {
	// Compile 将图编译为可运行的 Runnable。
	// 编译时可通过 opts 传入检查点存储等配置。
	Compile(ctx context.Context, opts ...compose.GraphCompileOption) (compose.Runnable[I, O], error)
}

// InvokableGraphTool 是支持普通调用的图工具。
// 将编译好的图通过 InvokableRun 方法暴露为工具接口。
//
// 泛型参数：
//   - I: 图的输入类型
//   - O: 图的输出类型
type InvokableGraphTool[I, O any] struct {
	compilable     Compilable[I, O]             // 可编译的图
	compileOptions []compose.GraphCompileOption // 编译选项
	tInfo          *schema.ToolInfo             // 工具元信息
}

// NewInvokableGraphTool 创建一个支持普通调用的图工具。
//
// 功能说明：
// 1. 通过 Go struct 反射生成工具的参数结构（JSON Schema）
// 2. 保存图的编译选项
//
// 参数：
//   - compilable: 可编译的图
//   - name: 工具名称
//   - desc: 工具描述
//   - opts: 图的编译选项（如控制流、状态管理等）
//
// 返回值：
//   - *InvokableGraphTool[I, O]: 创建的图工具
//   - error: 创建过程中的错误
func NewInvokableGraphTool[I, O any](compilable Compilable[I, O],
	name, desc string,
	opts ...compose.GraphCompileOption,
) (*InvokableGraphTool[I, O], error) {
	// 根据输入类型 I 生成工具的参数结构信息
	tInfo, err := utils.GoStruct2ToolInfo[I](name, desc)
	if err != nil {
		return nil, err
	}

	return &InvokableGraphTool[I, O]{
		compilable:     compilable,
		compileOptions: opts,
		tInfo:          tInfo,
	}, nil
}

// graphToolOptions 定义图工具的运行时选项。
// 用于在调用时动态指定 compose 选项。。
type graphToolOptions struct {
	composeOpts []compose.Option // compose 运行时选项
}

// WithGraphToolOption 创建一个工具选项，用于在调用图工具时传入 compose 选项。
//
// 参数：
//   - opts: compose 运行时选项
//
// 返回值：
//   - tool.Option: 封装了 compose 选项的工具选项
func WithGraphToolOption(opts ...compose.Option) tool.Option {
	// 使用 WrapImplSpecificOptFn 封装选项设置逻辑
	return tool.WrapImplSpecificOptFn(func(opt *graphToolOptions) {
		opt.composeOpts = opts
	})
}

// graphToolInterruptState 定义图工具中断时保存的状态。
// 中断发生时，将检查点数据和工具输入保存到状态中，
// 对话恢复时从中断状态恢复检查点，继续执行图流程。
type graphToolInterruptState struct {
	Data      []byte // 图检查点数据（用于恢复执行）
	ToolInput string // 原始的工具输入参数
}

// init 在包初始化时注册中断状态类型。
// 使用指定的名称注册，确保跨会话序列化时的稳定标识。
func init() {
	schema.RegisterName[*graphToolInterruptState]("_eino_graph_tool_interrupt_state")
}

// InvokableRun 实现工具接口的普通调用方法，执行图工具。
//
// 功能说明：
// 执行流程：
// 1. 根据是否中断过，选择恢复模式或首次执行模式
//   - 首次执行：创建空的检查点存储，编译图
//   - 恢复执行：从中断状态中恢复检查点数据，编译图
//
// 2. 解析工具输入参数（JSON -> 输入类型 I）
// 3. 调用图的 Invoke 方法执行
// 4. 处理中断：如果图执行产生中断，将检查点数据保存为工具中断状态
// 5. 将输出序列化为 JSON 返回
//
// 参数：
//   - ctx: 上下文（包含中断和恢复状态）
//   - input: 工具的 JSON 格式输入参数
//   - opts: 工具选项（可包含 compose 选项）
//
// 返回值：
//   - string: 图执行输出（JSON 格式）
//   - error: 错误信息（含中断信息）
func (g *InvokableGraphTool[I, O]) InvokableRun(ctx context.Context, input string,
	opts ...tool.Option,
) (output string, err error) {
	// 定义运行时变量
	var (
		checkpointStore *graphToolStore        // 检查点存储
		inputParams     I                      // 解析后的输入参数
		originOutput    O                      // 图的原始输出
		runnable        compose.Runnable[I, O] // 编译后的可运行图
	)

	// 获取调用时指定的 compose 选项，并附加固定的检查点 ID
	callOpts := tool.GetImplSpecificOptions(&graphToolOptions{}, opts...).composeOpts
	callOpts = append(callOpts, compose.WithCheckPointID(graphToolCheckPointID))

	// 判断是否曾经中断过，并获取中断状态
	wasInterrupted, hasState, state := tool.GetInterruptState[*graphToolInterruptState](ctx)
	if wasInterrupted && hasState {
		// 恢复执行模式：使用中断前保存的输入
		input = state.ToolInput

		// 使用保存的检查点数据创建恢复用存储
		checkpointStore = newResumeStore(state.Data)

		// 重新编译图，注入恢复用的检查点存储
		compileOptions := make([]compose.GraphCompileOption, len(g.compileOptions)+1)
		copy(compileOptions, g.compileOptions)
		compileOptions[len(g.compileOptions)] = compose.WithCheckPointStore(checkpointStore)

		if runnable, err = g.compilable.Compile(ctx, compileOptions...); err != nil {
			return "", err
		}
	} else {
		// 首次执行模式：创建空的检查点存储
		checkpointStore = newEmptyStore()

		// 编译图，注入新的检查点存储
		compileOptions := make([]compose.GraphCompileOption, len(g.compileOptions)+1)
		copy(compileOptions, g.compileOptions)
		compileOptions[len(g.compileOptions)] = compose.WithCheckPointStore(checkpointStore)

		if runnable, err = g.compilable.Compile(ctx, compileOptions...); err != nil {
			return "", err
		}
	}

	// 创建输入类型的实例并解析 JSON 参数
	inputParams = NewInstance[I]()
	if err = sonic.UnmarshalString(input, &inputParams); err != nil {
		return "", err
	}

	// 执行图（调用 Invoke）
	originOutput, err = runnable.Invoke(ctx, inputParams, callOpts...)
	if err != nil {
		// 检查错误是否是图的中断
		_, ok := compose.ExtractInterruptInfo(err)
		if !ok {
			return "", err // 非中断错误，直接返回
		}

		// 图产生了中断：从检查点存储中获取中断时的状态数据
		interruptErr := err
		data, existed, getErr := checkpointStore.Get(ctx, graphToolCheckPointID)
		if getErr != nil {
			return "", getErr
		}
		if !existed {
			return "", fmt.Errorf("interrupt has happened, but checkpoint not exist in store")
		}

		// 将中断信息组装为复合中断错误返回
		// 其中包含检查点数据，供后续恢复使用
		return "", tool.CompositeInterrupt(ctx, "graph tool interrupt", &graphToolInterruptState{
			Data:      data,  // 检查点状态
			ToolInput: input, // 原始输入
		}, interruptErr)
	}

	// 将输出序列化为 JSON 返回
	return sonic.MarshalString(originOutput)
}

// Info 返回图工具的工具元信息。
//
// 参数：
//   - _: 上下文（未使用）
//
// 返回值：
//   - *schema.ToolInfo: 工具信息
//   - error: 错误信息
func (g *InvokableGraphTool[I, O]) Info(_ context.Context) (*schema.ToolInfo, error) {
	return g.tInfo, nil
}

// StreamableGraphTool 是支持流式调用的图工具。
// 与 InvokableGraphTool 类似，但通过 StreamableRun 提供流式输出能力。
//
// 泛型参数：
//   - I: 图的输入类型
//   - O: 图的输出类型
type StreamableGraphTool[I, O any] struct {
	compilable     Compilable[I, O]             // 可编译的图
	compileOptions []compose.GraphCompileOption // 编译选项
	tInfo          *schema.ToolInfo             // 工具元信息
}

// NewStreamableGraphTool 创建一个支持流式调用的图工具。
//
// 功能说明：
// 与 NewInvokableGraphTool 类似，通过反射生成参数结构，
// 但提供了流式调用（StreamableRun）能力。
//
// 参数：
//   - compilable: 可编译的图
//   - name: 工具名称
//   - desc: 工具描述
//   - opts: 图的编译选项
//
// 返回值：
//   - *StreamableGraphTool[I, O]: 创建的流式图工具
//   - error: 创建过程中的错误
func NewStreamableGraphTool[I, O any](compilable Compilable[I, O],
	name, desc string,
	opts ...compose.GraphCompileOption,
) (*StreamableGraphTool[I, O], error) {
	// 根据输入类型 I 生成工具参数结构信息
	tInfo, err := utils.GoStruct2ToolInfo[I](name, desc)
	if err != nil {
		return nil, err
	}

	return &StreamableGraphTool[I, O]{
		compilable:     compilable,
		compileOptions: opts,
		tInfo:          tInfo,
	}, nil
}

// Info 返回流式图工具的工具元信息。
//
// 参数：
//   - _: 上下文（未使用）
//
// 返回值：
//   - *schema.ToolInfo: 工具信息
//   - error: 错误信息
func (g *StreamableGraphTool[I, O]) Info(_ context.Context) (*schema.ToolInfo, error) {
	return g.tInfo, nil
}

// StreamableRun 实现流式工具接口，以流式方式执行图工具。
//
// 功能说明：
// 执行流程：
// 1. 根据是否中断过，选择恢复模式或首次执行模式（同 InvokableRun）
// 2. 解析输入参数
// 3. 在 goroutine 中调用图的 Stream 方法，逐块接收输出
// 4. 每个输出块序列化为 JSON 后通过流式读写器发送
// 5. 处理中断：中断信息通过流发送
//
// 参数：
//   - ctx: 上下文
//   - input: 工具的 JSON 格式输入参数
//   - opts: 工具选项
//
// 返回值：
//   - *schema.StreamReader[string]: 流式输出读取器
//   - error: 错误信息
func (g *StreamableGraphTool[I, O]) StreamableRun(ctx context.Context, input string,
	opts ...tool.Option,
) (*schema.StreamReader[string], error) {
	// 定义运行时变量
	var (
		checkpointStore *graphToolStore        // 检查点存储
		inputParams     I                      // 解析后的输入参数
		runnable        compose.Runnable[I, O] // 编译后的可运行图
		err             error
	)

	// 获取调用时指定的 compose 选项，并附加固定的检查点 ID
	callOpts := tool.GetImplSpecificOptions(&graphToolOptions{}, opts...).composeOpts
	callOpts = append(callOpts, compose.WithCheckPointID(graphToolCheckPointID))

	// 判断是否曾经中断过，并获取中断状态
	wasInterrupted, hasState, state := tool.GetInterruptState[*graphToolInterruptState](ctx)
	if wasInterrupted && hasState {
		// 恢复执行模式
		input = state.ToolInput

		// 使用恢复的检查点数据创建存储
		checkpointStore = newResumeStore(state.Data)

		// 重新编译图，注入恢复用的检查点存储
		compileOptions := make([]compose.GraphCompileOption, len(g.compileOptions)+1)
		copy(compileOptions, g.compileOptions)
		compileOptions[len(g.compileOptions)] = compose.WithCheckPointStore(checkpointStore)

		if runnable, err = g.compilable.Compile(ctx, compileOptions...); err != nil {
			return nil, err
		}
	} else {
		// 首次执行模式
		checkpointStore = newEmptyStore()

		compileOptions := make([]compose.GraphCompileOption, len(g.compileOptions)+1)
		copy(compileOptions, g.compileOptions)
		compileOptions[len(g.compileOptions)] = compose.WithCheckPointStore(checkpointStore)

		if runnable, err = g.compilable.Compile(ctx, compileOptions...); err != nil {
			return nil, err
		}
	}

	// 创建输入类型实例并解析 JSON 参数
	inputParams = NewInstance[I]()
	if err = sonic.UnmarshalString(input, &inputParams); err != nil {
		return nil, err
	}

	// 创建字符串类型的流式读写器管道（缓冲区）
	sr, sw := schema.Pipe[string](1)

	// 在独立 goroutine 中执行图的流式调用
	// 这样调用方可以立即获得读取器，异步接收输出
	go func() {
		defer sw.Close() // 确保流结束时关闭发送端

		// 调用图的 Stream 方法，获取输出流
		outputStream, err := runnable.Stream(ctx, inputParams, callOpts...)
		if err != nil {
			// 检查是否是中断错误
			_, ok := compose.ExtractInterruptInfo(err)
			if !ok {
				// 非中断错误
				sw.Send("", err)
				return
			}
			// 中断错误：收集检查点数据并构造复合中断
			interruptErr := err
			data, existed, getErr := checkpointStore.Get(ctx, graphToolCheckPointID)
			if getErr != nil {
				sw.Send("", getErr)
				return
			}
			if !existed {
				sw.Send("", fmt.Errorf("interrupt has happened, but checkpoint not exist in store"))
				return
			}

			// 将中断信息（含检查点数据）通过流发送
			sw.Send("", tool.CompositeInterrupt(ctx, "graph tool interrupt", &graphToolInterruptState{
				Data:      data,
				ToolInput: input,
			}, interruptErr))
			return
		}

		// 确保输出流资源被释放
		defer outputStream.Close()

		// 逐块读取图的输出流
		for {
			chunk, err := outputStream.Recv()
			if err != nil {
				if err == io.EOF {
					break // 流正常结束
				}
				// 检查是否是中断错误
				_, ok := compose.ExtractInterruptInfo(err)
				if !ok {
					sw.Send("", err)
					return
				}
				// 中断错误处理（同上）
				interruptErr := err
				data, existed, getErr := checkpointStore.Get(ctx, graphToolCheckPointID)
				if getErr != nil {
					sw.Send("", getErr)
					return
				}
				if !existed {
					sw.Send("", fmt.Errorf("interrupt has happened, but checkpoint not exist in store"))
					return
				}

				sw.Send("", tool.CompositeInterrupt(ctx, "graph tool interrupt", &graphToolInterruptState{
					Data:      data,
					ToolInput: input,
				}, interruptErr))
				return
			}

			// 将输出块序列化为 JSON 并通过流发送
			chunkStr, err := sonic.MarshalString(chunk)
			if err != nil {
				sw.Send("", err)
				return
			}
			// 发送成功且流已关闭时，终止循环
			if closed := sw.Send(chunkStr, nil); closed {
				return
			}
		}
	}()

	// 返回读取器给调用方
	return sr, nil
}

// graphToolCheckPointID 定义图工具使用的固定检查点 ID。
// 用于在检查点存储中标识图执行的状态数据。
const graphToolCheckPointID = "graph_tool_checkpoint_id"

// newEmptyStore 创建一个空的检查点存储。
// 用于首次执行图工具时。
//
// 参数：无
// 返回值：
//   - *graphToolStore: 空的检查点存储
func newEmptyStore() *graphToolStore {
	return &graphToolStore{}
}

// newResumeStore 创建一个包含恢复数据的检查点存储。
// 用于从中断状态恢复图执行时。
//
// 参数：
//   - data: 中断时保存的检查点数据
//
// 返回值：
//   - *graphToolStore: 包含恢复数据的检查点存储
func newResumeStore(data []byte) *graphToolStore {
	return &graphToolStore{
		Data:  data,
		Valid: true,
	}
}

// graphToolStore 是图工具使用的简易检查点存储实现。
// 实现了 compose.CheckPointStore 接口所需的基本读写能力。
type graphToolStore struct {
	Data  []byte // 存储的检查点数据
	Valid bool   // 是否包含有效数据
}

// Get 从存储中获取检查点数据。
//
// 参数：
//   - _: 上下文（未使用）
//   - _: 检查点 ID（未使用，本实现仅保存单一数据）
//
// 返回值：
//   - []byte: 检查点数据
//   - bool: 是否存在有效数据
//   - error: 错误信息（始终为 nil）
func (m *graphToolStore) Get(_ context.Context, _ string) ([]byte, bool, error) {
	// 仅在 Valid 为 true 时返回数据
	if m.Valid {
		return m.Data, true, nil
	}
	return nil, false, nil
}

// Set 将检查点数据存储到内存中。
//
// 参数：
//   - _: 上下文（未使用）
//   - _: 检查点 ID（未使用）
//   - checkPoint: 检查点数据
//
// 返回值：
//   - error: 错误信息（始终为 nil）
func (m *graphToolStore) Set(_ context.Context, _ string, checkPoint []byte) error {
	// 保存数据并标记为有效
	m.Data = checkPoint
	m.Valid = true
	return nil
}

// NewInstance 通过反射创建一个泛型类型 T 的零值实例。
//
// 功能说明：
// 根据类型的种类（Kind）创建合适的实例：
// - Map: 创建空的 map
// - Slice/Array: 创建空的切片
// - Pointer: 递归创建指针链对应的实例
// - 其他类型（struct 等）: 返回零值
//
// 参数：
//   - 无
//
// 返回值：
//   - T: 创建的实例
func NewInstance[T any]() T {
	// 获取类型 T 的反射类型
	typ := TypeOf[T]()

	switch typ.Kind() {
	case reflect.Map:
		// 创建空的 map 实例
		return reflect.MakeMap(typ).Interface().(T)
	case reflect.Slice, reflect.Array:
		// 创建空的切片实例
		return reflect.MakeSlice(typ, 0, 0).Interface().(T)
	case reflect.Pointer:
		// 处理指针类型：递归实例化指针链
		typ = typ.Elem()
		origin := reflect.New(typ) // 创建最外层指针
		inst := origin

		// 遍历多级指针（如 **T -> *T -> T）
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
			inst = inst.Elem()
			inst.Set(reflect.New(typ)) // 逐级创建内部指针
		}

		return origin.Interface().(T)
	default:
		// 其他类型（struct、int、string 等）返回零值
		var t T
		return t
	}
}

// TypeOf 获取泛型类型 T 的反射类型。
//
// 参数：
//   - 无
//
// 返回值：
//   - reflect.Type: 类型 T 的反射类型
func TypeOf[T any]() reflect.Type {
	return reflect.TypeOf((*T)(nil)).Elem()
}
