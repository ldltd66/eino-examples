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
 * 文件功能说明（debug/chain/chain.go）
 *
 * 本文件属于 eino devops 调试示例的 chain 包，演示如何通过 Eino 的 compose
 * 组件库构建一个最基础的链（Chain）并调用它。
 *
 * Chain（链）是 Eino 中一种按顺序（线性）执行节点组成的组合组件：上一个节点的
 * 输出会自动作为下一个节点的输入。本示例构建了一个由两个 Lambda 节点
 * （c1、c2）串行组成的链，并注册到 eino dev 调试服务器，方便在浏览器中观察
 * 每个节点的输入输出与执行顺序。
 *
 * 执行流程概览：
 *   c1（节点1）--输入输出传递--> c2（节点2）
 */

package chain

import (
	"context"

	// compose 是 Eino 的组合（编排）核心包，提供 Chain/Graph/Workflow 等组件的构建与编译
	"github.com/cloudwego/eino/compose"

	// logs 是内部统一的日志封装
	"github.com/cloudwego/eino-examples/internal/logs"
)

// RegisterSimpleChain 注册并运行一个简单的链（Chain）示例。
//
// 功能：
//  1. 创建一个输入、输出类型均为 string 的链；
//  2. 用 compose.Lambda 定义两个串行节点 c1、c2，分别向文本追加不同的后缀；
//  3. 编译链并将其运行结果打印出来，同时该链会被 eino dev 调试服务器管理，
//     可在浏览器调试界面中查看其拓扑与执行过程。
//
// 参数：
//   - ctx：上下文，用于控制编译和执行过程中的取消、超时与信息传递。
//
// 返回值：
//   - 无。结果通过 logs 日志输出，错误则记录日志后返回。
func RegisterSimpleChain(ctx context.Context) {
	// 创建一个输入输出类型均为 string 的链。
	// 泛型参数 [string, string] 分别表示链的输入类型与输出类型。
	chain := compose.NewChain[string, string]()

	// c1：第一个节点，可被“直接调用（Invoke）”的 Lambda 节点。
	// 输入字符串后面追加 " process by node_1,"，模拟一次文本处理。
	c1 := compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_1,", nil
	})

	// c2：第二个节点，同样的模式，追加 " process by node_2,"。
	c2 := compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_2,", nil
	})

	// 把两个节点按顺序追加到链中，并给每个节点命名（节点名会显示在调试/可视化界面中）。
	// AppendLambda 支持链式调用：若链中没有输入节点，第一个节点即作为入口。
	chain.AppendLambda(c1, compose.WithNodeName("c1")).
		AppendLambda(c2, compose.WithNodeName("c2"))

	// 编译链，把构建好的节点/边结构编译为可运行的可执行组件（runnable）。
	// 编译阶段会校验拓扑是否正确（如入口/出口是否缺失）。
	r, err := chain.Compile(ctx)
	if err != nil {
		logs.Infof("compile chain failed, err=%v", err)
		return
	}

	// 调用（Invoke）编译后的链：传入初始文本，得到最终输出。
	message, err := r.Invoke(ctx, "eino chain test")
	if err != nil {
		logs.Infof("invoke chain failed, err=%v", err)
		return
	}

	// 打印链的执行结果。
	// 预期输出："eino simple chain output is: eino chain test process by node_1, process by node_2,"
	logs.Infof("eino simple chain output is: %v", message)
}
