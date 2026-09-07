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

/*
 * 文件功能说明（debug/graph/state_graph.go）
 *
 * 本文件属于 eino devops 调试示例的 graph 包，演示如何构建一个带有
 * “本地状态（Local State）”的图（Graph），并注册到 eino dev 调试服务器。
 *
 * 与普通图相比，带状态图在每次执行时会先通过“状态构造函数”创建一个本地状态对象
 * （本示例为 nodeState），图在执行过程中各节点可以通过 PreHandler/PostHandler
 * 读取或修改这个状态，从而实现节点间的数据共享与累积（例如记录历史消息）。
 *
 * 本示例的拓扑结构为一条线性链路：
 *   START --> node_1 --> node_2 --> node_3 --> END
 *  每个节点都会：把收到的新消息追加到状态的 Messages 中（PreHandler 阶段），
 *  然后执行各自的文本处理逻辑，最终把结果逐级传递下去。
 */

package graph

import (
	"context"

	// compose 是 Eino 的组合（编排）核心包，提供 Graph/Chain/Workflow 等组件的构建与编译
	"github.com/cloudwego/eino/compose"

	// logs 是内部统一的日志封装
	"github.com/cloudwego/eino-examples/internal/logs"
)

// nodeState 是图执行过程中的本地状态类型。
//
// 字段说明：
//   - Messages：string 切片，用于在图的执行过程中累积各节点接收到的输入消息，
//     演示了状态如何在多个节点之间传递与累积。
type nodeState struct {
	Messages []string
}

// RegisterSimpleStateGraph 注册并运行一个带本地状态（nodeState）的图（Graph）示例。
//
// 功能：
//  1. 定义一个返回 *nodeState 的状态构造函数，每次执行图时都会调用它创建全新状态；
//  2. 创建 3 个串行节点 node_1、node_2、node_3，每个节点都通过
//     WithStatePreHandler 在真正执行前把输入消息记录到状态中；
//  3. 依次连接 START -> node_1 -> node_2 -> node_3 -> END，编译后调用并打印结果。
//
// 参数：
//   - ctx：上下文，用于控制编译和执行过程中的取消、超时与信息传递。
//
// 返回值：
//   - 无。结果通过 logs 日志输出，错误则记录日志后返回。
//
// 说明：
//   - WithGenLocalState 用于传入状态构造函数；
//   - WithStatePreHandler 是“预处理钩子”，会在节点 Lambda 执行之前被调用，
//     这里用它向共享状态写入数据，是了解 Eino 状态机制的关键示例。
func RegisterSimpleStateGraph(ctx context.Context) {
	// 状态构造函数：每次调用执行都会生成一个全新的、空的 nodeState。
	// 这里预分配了长度为 0、容量为 3 的 Messages 切片，避免后续扩容。
	stateFunction := func(ctx context.Context) *nodeState {
		s := &nodeState{
			Messages: make([]string, 0, 3),
		}
		return s
	}

	// 创建输入输出类型均为 string 的图，并指定本地状态类型为 *nodeState。
	sg := compose.NewGraph[string, string](compose.WithGenLocalState(stateFunction))

	// 添加节点 node_1：
	//   - 核心 Lambda：在输入字符串后追加 " process by node_1,"；
	//   - WithStatePreHandler：在 Lambda 执行前把输入消息追加到状态的 Messages 中，
	//     然后原样返回 input，不改变节点实际收到的输入。
	_ = sg.AddLambdaNode("node_1", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_1,", nil
	}), compose.WithStatePreHandler(func(ctx context.Context, input string, state *nodeState) (string, error) {
		state.Messages = append(state.Messages, input)
		return input, nil
	}))

	// 添加节点 node_2：逻辑与 node_1 一致，仅追加文本不同。
	_ = sg.AddLambdaNode("node_2", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_2,", nil
	}), compose.WithStatePreHandler(func(ctx context.Context, input string, state *nodeState) (string, error) {
		state.Messages = append(state.Messages, input)
		return input, nil
	}))

	// 添加节点 node_3：同上，追加文本 " process by node_3,"。
	_ = sg.AddLambdaNode("node_3", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_3,", nil
	}), compose.WithStatePreHandler(func(ctx context.Context, input string, state *nodeState) (string, error) {
		state.Messages = append(state.Messages, input)
		return input, nil
	}))

	// 建立连线：图的入口 START 连接到首个节点 node_1。
	_ = sg.AddEdge(compose.START, "node_1")

	// 依次串联后续节点：node_1 -> node_2
	_ = sg.AddEdge("node_1", "node_2")

	// node_2 -> node_3
	_ = sg.AddEdge("node_2", "node_3")

	// 最后一个节点 node_3 连接到图的出口 END。
	_ = sg.AddEdge("node_3", compose.END)

	// 编译图，校验拓扑并将图编译为可运行组件。
	r, err := sg.Compile(ctx)
	if err != nil {
		logs.Errorf("compile state graph failed, err=%v", err)
		return
	}

	// 调用图：以 "eino state graph test" 作为初始输入。
	// 执行过程中 node_1、node_2、node_3 的 PreHandler 会依次把收到的消息
	// 记录到共享状态 nodeState.Messages 中。
	message, err := r.Invoke(ctx, "eino state graph test")
	if err != nil {
		logs.Errorf("invoke state graph failed, err=%v", err)
		return
	}

	// 打印最终结果。
	// 预期输出："eino simple state graph output is: eino state graph test process by node_1, process by node_2, process by node_3,"
	logs.Infof("eino simple state graph output is: %v", message)
}
