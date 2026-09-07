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

// 本文件演示 eino Workflow 的基本用法（场景1：简单 Workflow）。
//
// Workflow 是 eino 中一种声明式的编排方式，与 Graph 类似但语法更简洁。
// Workflow 的核心特点：
//   - 节点通过 AddInput/AddDependency 连接，自动建立数据和控制依赖
//   - 支持字段映射（FieldMapping），精确控制数据在节点间的流转
//   - 支持静态值注入（SetStaticValue）和数据依赖控制（WithNoDirectDependency）
//   - 最终编译为 Runnable，支持 Invoke 和 Transform 调用
//
// 本示例展示了一个最简单的 Workflow：START → lambda → END
// 由于所有字段映射都是 ALL-to-ALL（使用 AddInput 不带字段映射），
// 这个 Workflow 等价于 Graph: START -> lambda -> END。
package main

import (
	"context"
	"os"
	"strconv"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/internal/logs"
)

// main 创建并调用一个只包含单个 Lambda 节点的简单 Workflow。
//
// 执行流程：输入 int 值 → Lambda 将其转换为 string → 输出 string
func main() {
	// ========== 初始化 CozeLoop 链路追踪 ==========
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID") // CozeLoop 链路追踪配置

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

	// ========== 创建 Workflow ==========
	// 泛型参数 [int, string]：输入类型为 int，输出类型为 string
	wf := compose.NewWorkflow[int, string]()

	// ========== 添加 Lambda 节点 ==========
	// "lambda" 节点接收 int，返回 string（将整数转为字符串）
	wf.AddLambdaNode("lambda", compose.InvokableLambda(
		func(ctx context.Context, in int) (string, error) {
			return strconv.Itoa(in), nil
		})).
		// 从 START 连接到 lambda 节点
		// AddInput 的效果是同时建立：
		//   1. 控制依赖：lambda 在 START 之后执行
		//   2. 数据依赖：START 的全部输出作为 lambda 的输入
		AddInput(compose.START)

	// ========== 连接到 END ==========
	// 获取 Workflow 的 END 节点，用于方法链式调用
	wf.End().
		// 将 lambda 的全部输出作为 END 的输出
		AddInput("lambda")

	// ========== 编译 Workflow ==========
	// Compile 将 Workflow 编译为可执行的 Runnable
	run, err := wf.Compile(context.Background())
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// ========== 调用 Workflow ==========
	// 输入整数 1，期望输出字符串 "1"
	result, err := run.Invoke(context.Background(), 1)
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	logs.Infof("%v", result) // 输出: 1
}
