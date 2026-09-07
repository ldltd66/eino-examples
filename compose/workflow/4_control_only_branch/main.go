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

// 本文件演示 eino Workflow 的条件分支和"仅控制依赖"模式（场景4：Control-Only Branch）。
//
// 核心概念：
//   - AddDependency("node")：仅建立控制依赖，不传递数据
//     上游节点完成后下游才能执行，但数据独立
//   - AddInputWithOptions + WithNoDirectDependency：仅建立数据依赖
//     上游节点传递数据但不影响下游的执行时机
//   - AddBranch：添加条件分支，根据运行时结果选择执行路径
//
// 本示例模拟一个竞价场景：
//   - bidder1(b1)：出价 + 1.0
//   - bidder2(b2)：出价 + 2.0
//   - announcer：在 b1 之后宣布 b1 已出价（仅控制依赖）
//   - Branch：如果 b1 的出价 > 5.0，直接结束；否则继续 b2
//
// 执行流程（假设输入 3.0）：
//
//	START → b1(3.0+1=4.0) → Branch(4.0 <= 5.0) → b2(3.0+2=5.0) → END
//	START → announcer（在 b1 完成后执行，仅控制依赖）
//
// 输出：{"bidder1": 4.0, "bidder2": 5.0}
package main

import (
	"context"
	"os"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/devops/visualize"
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

	// bidder1：将输入值加 1.0
	bidder1 := func(ctx context.Context, in float64) (float64, error) {
		return in + 1.0, nil
	}

	// bidder2：将输入值加 2.0
	bidder2 := func(ctx context.Context, in float64) (float64, error) {
		return in + 2.0, nil
	}

	// announcer：宣布 bidder1 已出价（不关心输入值）
	announcer := func(ctx context.Context, in any) (any, error) {
		logs.Infof("bidder1 had lodged his bid!")
		return nil, nil
	}

	// ========== 创建 Workflow ==========
	wf := compose.NewWorkflow[float64, map[string]float64]()

	// ========== b1 节点：bidder1 ==========
	wf.AddLambdaNode("b1", compose.InvokableLambda(bidder1)).
		AddInput(compose.START) // 输入直接来自 START

	// ========== announcer 节点：仅控制依赖 ==========
	// 使用 AddDependency 而不是 AddInput
	// 效果：announcer 在 b1 之后执行（控制依赖），但不接收 b1 的数据
	wf.AddLambdaNode("announcer", compose.InvokableLambda(announcer)).
		AddDependency("b1") // 仅控制依赖，不传递数据

	// ========== 条件分支 ==========
	// 根据 b1 的输出值决定后续路径：
	//   - 如果 b1 输出 > 5.0 → 直接到 END
	//   - 如果 b1 输出 <= 5.0 → 继续执行 b2
	wf.AddBranch("b1", compose.NewGraphBranch(func(ctx context.Context, in float64) (string, error) {
		if in > 5.0 {
			return compose.END, nil
		}
		return "b2", nil
	}, map[string]bool{compose.END: true, "b2": true})) // 声明所有可能的分支目标

	// ========== b2 节点：bidder2 ==========
	wf.AddLambdaNode("b2", compose.InvokableLambda(bidder2)).
		// b2 在 b1 之后执行（通过分支依赖），
		// 但不依赖 b1 的输出数据，
		// 即 b2 条件性地依赖 b1，但不传递数据
		AddInputWithOptions(compose.START, nil, compose.WithNoDirectDependency())

	// ========== 连接到 END ==========
	// 分别将 b1 和 b2 的输出映射到输出 map 的不同字段
	wf.End().AddInput("b1", compose.ToField("bidder1")).
		AddInput("b2", compose.ToField("bidder2"))

	// ========== 编译（带 Mermaid 可视化） ==========
	gen := visualize.NewMermaidGenerator("compose/workflow/4_control_only_branch")
	runner, err := wf.Compile(context.Background(), compose.WithGraphCompileCallbacks(gen), compose.WithGraphName("Workflow-Control-Only-Branch"))
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// Mermaid markdown 和图片会自动生成到 compose/workflow/4_control_only_branch 目录

	// ========== 调用 Workflow ==========
	// 输入 3.0：b1 输出 4.0（<=5.0），所以走 b2 分支
	// b2 输出 5.0（3.0+2.0）
	// 最终结果：{"bidder1": 4.0, "bidder2": 5.0}
	result, err := runner.Invoke(context.Background(), 3.0)
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	logs.Infof("%v", result)
}
