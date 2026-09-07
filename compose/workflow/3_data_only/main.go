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
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
*/

// 本文件演示 eino Workflow 的"数据依赖"模式（场景3：Data-Only Dependency）。
//
// 在 Workflow 中，AddInput 默认同时建立控制依赖和数据依赖：
//   - 控制依赖：上游节点执行完成后，下游节点才能执行
//   - 数据依赖：上游节点的输出传递给下游节点作为输入
//
// 使用 WithNoDirectDependency() 选项可以创建"仅数据依赖"：
//   - 上游节点的执行状态不影响下游节点是否执行
//   - 上游节点只是向下游传递一个字段的数据
//   - 下游节点可以与其他节点并行执行
//
// 本示例实现一个计算器工作流：
//   - 输入：包含 Add（整数数组）和 Multiply（乘数）的 calculator 结构体
//   - adder 节点：对 Add 数组求和
//   - mul 节点：将 adder 的输出与 Multiply 相乘
//   - 输出：最终的计算结果
//
// 关键点：mul 节点有两个输入来源：
//  1. 从 adder 获取 A 值（数据依赖 + 控制依赖）
//  2. 从 START 获取 B 值（仅数据依赖，WithNoDirectDependency）
//
// 执行流程：
//
//	START ──FromField("Add")──→ adder ──ToField("A")──→ mul → END
//	START ──MapFields("Multiply"→"B")──→ mul (WithNoDirectDependency)
//
// 计算示例：Add=[2,5], Multiply=3 → adder 输出 7 → mul 输出 7*3=21
package main

import (
	"context"
	"os"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// ========== 初始化 CozeLoop 链路追踪 ==========
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")

	ctx := context.Background()
	var handlers []callbacks.Handler
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			panic(err)
		}
		defer client.Close(ctx)
		handlers = append(handlers, clc.NewLoopHandler(client))
	}
	callbacks.AppendGlobalHandlers(handlers...)

	// calculator 是 Workflow 的输入类型
	type calculator struct {
		Add      []int // 待求和的整数数组
		Multiply int   // 乘数
	}

	// adder 对输入的整数数组求和
	adder := func(ctx context.Context, in []int) (out int, err error) {
		for _, i := range in {
			out += i
		}
		return out, nil
	}

	// mul 是乘法运算的输入类型
	type mul struct {
		A int // 被乘数（来自 adder 的输出）
		B int // 乘数（来自 START 的 Multiply 字段）
	}

	// multiplier 执行乘法运算
	multiplier := func(ctx context.Context, m mul) (int, error) {
		return m.A * m.B, nil
	}

	// ========== 创建 Workflow ==========
	wf := compose.NewWorkflow[calculator, int]()

	// ========== adder 节点：求和 ==========
	// 使用 FromField("Add") 从 START 输出的 Add 字段提取数据
	wf.AddLambdaNode("adder", compose.InvokableLambda(adder)).
		AddInput(compose.START, compose.FromField("Add"))

	// ========== mul 节点：乘法 ==========
	wf.AddLambdaNode("mul", compose.InvokableLambda(multiplier)).
		// 输入 A：从 adder 的输出获取（数据依赖 + 控制依赖）
		AddInput("adder", compose.ToField("A")).
		// 输入 B：从 START 的 Multiply 字段获取
		// 关键：使用 WithNoDirectDependency() 创建"仅数据依赖"
		// 这意味着 START 节点的执行状态不影响 mul 节点的执行时机
		// mul 只是借用 START 的一个字段数据
		AddInputWithOptions(compose.START, []*compose.FieldMapping{compose.MapFields("Multiply", "B")},
			compose.WithNoDirectDependency())

	// ========== 连接到 END ==========
	wf.End().AddInput("mul")

	// ========== 编译和调用 ==========
	runner, err := wf.Compile(context.Background())
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// 输入：Add=[2,5], Multiply=3
	// 计算过程：adder(2+5=7) → mul(7*3=21)
	result, err := runner.Invoke(context.Background(), calculator{
		Add:      []int{2, 5},
		Multiply: 3,
	})
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	logs.Infof("%d", result) // 输出: 21
}
