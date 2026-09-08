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
// 本文件是"监督者（Supervisor）"多代理示例的程序入口：
// 1. 注册全局输入日志回调（打印每次模型输入）、若配置了 COZE 循环上传则开启 trace span；
// 2. 构建监督者（主管 + 研究代理 + 数学代理，见 agent.go）并运行查询：
//    "查询 2024 年美国与纽约州 GDP，以及纽约州占美国 GDP 的比例"，其中运算部分
//    由主管分派给数学代理完成；
// 3. 循环消费并打印事件，保存最后一条输出消息作为 span 结束信息。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（Runner、消息提取）
// - github.com/cloudwego/eino/callbacks: 全局回调
// - github.com/cloudwego/eino-examples/adk/common/{model,prints,trace}: 模型回调、事件打印、调用链追踪
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/callbacks"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
)

func main() {
	ctx := context.Background()

	// 注册模型输入日志回调
	callbacks.AppendGlobalHandlers(model.GetInputLoggerCallback())

	// 若配置了 COZE 循环上传，则开启 trace
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx)

	// 构建监督者（主管 + 研究代理 + 数学代理）
	sv, err := buildSupervisor(ctx)
	if err != nil {
		log.Fatalf("build supervisor failed: %v", err)
	}

	query := "find US and New York state GDP in 2024. what % of US GDP was New York state?"

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           sv,
		EnableStreaming: true,
	})

	// 开始 trace span，记录待执行的查询
	ctx, endSpanFn := startSpanFn(ctx, "Supervisor", query)

	iter := runner.Query(ctx, query)

	fmt.Println("\nuser query: ", query)

	// 消费全部事件：打印事件，并记录最后一条助手输出消息
	var lastMessage adk.Message
	for {
		event, hasEvent := iter.Next()
		if !hasEvent {
			break
		}

		prints.Event(event)

		if event.Output != nil {
			if msg, _, getErr := adk.GetMessage(event); getErr == nil {
				lastMessage = msg
			}
		}
	}

	// 结束 span
	endSpanFn(ctx, lastMessage)

	// 等待所有 span 上传完成
	time.Sleep(5 * time.Second)
}
