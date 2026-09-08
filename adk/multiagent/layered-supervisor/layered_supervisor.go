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
// 本文件是"层级监督者（Layered Supervisor）"示例的程序入口：
// 1. 若配置了 COZE 循环上传则开启 trace span；
// 2. 构建多层级监督者（顶层主管 -> 数学主管 -> 加减乘除子代理，见 agent.go），
//    并运行查询："查询美国与纽约州 2024 年 GDP 占比，再乘以 1.589"；
//    顶层主管把检索分给研究代理、运算分给数学主管，数学主管再分给各算术子代理；
// 3. 循环消费并打印事件，记录最后一条输出消息作为 span 结束信息。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（Runner、消息提取）
// - github.com/cloudwego/eino-examples/adk/common/{prints,trace}: 事件打印、调用链追踪
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/cloudwego/eino/adk"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
)

func main() {
	ctx := context.Background()

	// 若配置了 COZE 循环上传，则开启 trace
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx)

	// 构建层级监督者
	sv, err := buildSupervisor(ctx)
	if err != nil {
		log.Fatalf("build layered supervisor failed: %v", err)
	}

	query := "find US and New York state GDP in 2024. what % of US GDP was New York state? " +
		"Then multiply that percentage by 1.589."

	// 开始 trace span
	ctx, endSpanFn := startSpanFn(ctx, "layered-supervisor", query)
	iter := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           sv,
	}).Query(ctx, query)

	fmt.Println("\nuser query: ", query)

	// 消费全部事件：打印事件，记录最后一条助手输出消息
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

	endSpanFn(ctx, lastMessage)

	// 等待所有 span 上传完成
	time.Sleep(5 * time.Second)
}
