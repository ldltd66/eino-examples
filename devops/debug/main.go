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
 * 文件功能说明（debug/main.go）
 *
 * 本文件是 eino devops（调试/可视化工具）示例程序的主入口（main 函数所在的文件）。
 * 它完整演示了如何搭建一个基于 Eino 框架、并且可以被 eino dev 调试工具所管理的应用，
 * 整个流程包含以下几个步骤：
 *
 *  1. 配置 CozeLoop 在线追踪服务（可选）：
 *     - 从环境变量 COZELOOP_API_TOKEN 与 COZELOOP_WORKSPACE_ID 读取凭据；
 *     - 只有当两者同时非空时，才会创建 CozeLoop 客户端，并把其 callback Handler
 *       追加到 Eino 的全局回调中（callbacks.AppendGlobalHandlers），
 *       从而把图/链每次执行的轨迹上报到 CozeLoop 平台（https://loop.coze.cn），
 *       方便在线查看执行链路、耗时与输入输出。
 *
 *  2. 初始化 eino dev 调试服务器：
 *     - 调用 devops.Init(ctx) 启动本地调试服务，供开发者在浏览器中
 *       交互式地查看/调试后续注册的 Graph、Chain 等组件。
 *
 *  3. 注册演示用的各类组件：
 *     - chain.RegisterSimpleChain       —— 简单链（Chain）示例；
 *     - graph.RegisterSimpleGraph       —— 简单图（Graph）示例；
 *     - graph.RegisterSimpleStateGraph  —— 带本地状态（State）的图示例；
 *     - graph.RegisterAnyInputGraph     —— 输入类型为 map[string]any 的图示例。
 *
 *  4. 阻塞等待退出信号：
 *     - 监听 SIGINT（Ctrl+C）/ SIGTERM 信号，收到后打印退出日志并结束进程，
 *       保证调试服务在期间持续运行、不会因 main 函数提前返回而退出。
 */

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	// clc 是 eino-ext 提供的 CozeLoop 回调封装，用于把 Eino 的执行事件上报到 CozeLoop 平台
	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	// devops 是 eino-ext 提供的调试/DevOps 能力包，负责初始化本地调试服务器
	"github.com/cloudwego/eino-ext/devops"
	// callbacks 是 Eino 核心回调包，Handler 接口用于监听组件执行过程中的各类事件
	"github.com/cloudwego/eino/callbacks"
	// cozeloop-go 是 CozeLoop 平台的官方 Go SDK，用于创建追踪（Trace）客户端
	"github.com/coze-dev/cozeloop-go"

	// 以下为本地示例包：chain 提供简单链示例，graph 提供多种图示例
	"github.com/cloudwego/eino-examples/devops/debug/chain"
	"github.com/cloudwego/eino-examples/devops/debug/graph"
	// logs 是内部统一的日志封装，提供 Infof / Errorf 等结构化日志输出
	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 从环境变量中读取 CozeLoop 在线追踪所需的凭据。
	// 使用时请先在 https://loop.coze.cn/open/docs/cozeloop/go-sdk#4a8c980e 获取
	// API Token 与 Workspace ID，并设置到对应的环境变量中。
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")

	// 创建根 context，作为整个应用的基础上下文传给后续各个调用
	ctx := context.Background()

	// handlers 用于收集需要追加到 Eino 全局回调链上的 Handler 列表
	var handlers []callbacks.Handler

	// 只有当 API Token 与 Workspace ID 都配置了才启用 CozeLoop 在线追踪，
	// 否则跳过（不影响本地 eino dev 调试功能）。
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		// 创建 CozeLoop 客户端，携带 API Token 与 Workspace ID 配置项
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			// 客户端创建失败属于致命错误，直接 panic 终止程序
			panic(err)
		}
		// 确保程序退出前关闭客户端，释放连接资源
		defer client.Close(ctx)

		// 将 CozeLoop 的 Handler 加入列表，用于上报执行轨迹
		handlers = append(handlers, clc.NewLoopHandler(client))
	}

	// 将上面收集到的所有 Handler 追加到 Eino 全局回调中，
	// 之后所有图的执行过程都会触发这些回调（例如上报到 CozeLoop）。
	callbacks.AppendGlobalHandlers(handlers...)

	// 初始化 eino dev 调试服务器。
	// 成功后可访问本地调试页面，对注册的 Chain/Graph 进行交互式调试。
	err := devops.Init(ctx)
	if err != nil {
		// 初始化失败则记录错误日志并直接返回，不再注册任何示例组件
		logs.Errorf("[eino dev] init failed, err=%v", err)
		return
	}

	// 注册链、图与状态图等示例组件，供 eino dev 调试服务器展示和调用。
	chain.RegisterSimpleChain(ctx)
	graph.RegisterSimpleGraph(ctx)
	graph.RegisterSimpleStateGraph(ctx)
	graph.RegisterAnyInputGraph(ctx)

	// 阻塞等待进程退出信号（SIGINT：Ctrl+C；SIGTERM：kill 默认信号），
	// 以保持调试服务器持续运行，直到用户主动终止。
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs

	// 收到退出信号后，打印关闭日志并退出 main 函数
	logs.Infof("[eino dev] shutting down\n")
}
