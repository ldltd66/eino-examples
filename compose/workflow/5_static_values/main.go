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

// 本文件演示 eino Workflow 的静态值注入功能（场景5：Static Values）。
//
// 静态值（Static Values）允许在 Workflow 中为节点的输入字段设置固定值，
// 这些值在每次调用时都相同，不需要从上游节点传递。
//
// 使用方式：SetStaticValue([]string{"FieldPath"}, value)
//   - 可以设置嵌套字段路径（如 "A.B.C"）
//   - 静态值会在运行时注入到节点输入的对应字段中
//   - 如果同时有数据依赖和静态值，数据依赖优先
//
// 本示例模拟竞价场景：
//   - b1：出价，Price 来自 START，Budget 设为静态值 3.0
//   - Branch：根据 b1 出价决定是否继续
//   - b2：出价，Price 来自 START，Budget 设为静态值 4.0
//
// 执行流程：
//
//	START(3.0) → b1(Price=3.0, Budget=3.0) → Branch → b2(Price=3.0, Budget=4.0) → END
package main

import (
	"context"
	"math/rand"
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

	// bidInput 是竞价 Lambda 的输入类型
	type bidInput struct {
		Price  float64 // 出价（来自 START）
		Budget float64 // 预算（由静态值注入）
	}

	// bidder 执行竞价逻辑：
	//   - 如果出价 >= 预算，返回预算值
	//   - 否则返回 出价 + 随机值*预算（模拟竞价浮动）
	bidder := func(ctx context.Context, in bidInput) (float64, error) {
		if in.Price >= in.Budget {
			return in.Budget, nil
		}

		return in.Price + rand.Float64()*in.Budget, nil
	}

	// ========== 创建 Workflow ==========
	wf := compose.NewWorkflow[float64, map[string]float64]()

	// ========== b1 节点：第一个竞价者 ==========
	wf.AddLambdaNode("b1", compose.InvokableLambda(bidder)).
		// Price 字段：从 START 的输出映射
		AddInput(compose.START, compose.ToField("Price")).
		// Budget 字段：设置为静态值 3.0
		// 无论 START 输出什么，Budget 始终为 3.0
		SetStaticValue([]string{"Budget"}, 3.0)

	// ========== 条件分支 ==========
	// 如果 b1 输出 > 5.0 → 直接到 END
	// 如果 b1 输出 <= 5.0 → 继续执行 b2
	wf.AddBranch("b1", compose.NewGraphBranch(func(ctx context.Context, in float64) (string, error) {
		if in > 5.0 {
			return compose.END, nil
		}
		return "b2", nil
	}, map[string]bool{compose.END: true, "b2": true}))

	// ========== b2 节点：第二个竞价者 ==========
	wf.AddLambdaNode("b2", compose.InvokableLambda(bidder)).
		// b2 在 b1 之后执行（通过分支依赖），但不依赖 b1 的输出数据
		AddDependency("b1").
		// Price 字段：从 START 的输出映射
		AddInputWithOptions(compose.START, []*compose.FieldMapping{compose.ToField("Price")}, compose.WithNoDirectDependency()).
		// Budget 字段：设置为静态值 4.0（与 b1 不同的预算）
		SetStaticValue([]string{"Budget"}, 4.0)

	// ========== 连接到 END ==========
	wf.End().AddInput("b1", compose.ToField("bidder1")).
		AddInput("b2", compose.ToField("bidder2"))

	// ========== 编译和调用 ==========
	runner, err := wf.Compile(context.Background())
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// 输入 3.0：
	// b1: Price=3.0, Budget=3.0(静态值) → 3.0 >= 3.0 → 返回 3.0
	// 3.0 <= 5.0 → 继续 b2
	// b2: Price=3.0, Budget=4.0(静态值) → 3.0 < 4.0 → 返回 3.0+随机值*4.0
	result, err := runner.Invoke(context.Background(), 3.0)
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	logs.Infof("%v", result)
}
