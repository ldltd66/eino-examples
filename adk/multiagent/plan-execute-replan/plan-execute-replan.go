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
// 本文件是"规划-执行-重规划（Plan-Execute-Replan）"多代理示例的程序入口：
// 1. 若配置了 COZE 循环上传则开启 trace span；
// 2. 构建规划者、执行者、重规划者（见 agent 包）并用 planexecute 组装为入口代理
//    （最多循环 20 次）；
// 3. 运行查询："下个月北京 3 日游，需纽约出发机票、酒店推荐与必看景点"
//    （今天 2025-09-09，行程信息不明确，执行者会通过 ask_for_clarification 工具
//    在终端向用户澄清，例如询问出发日期）；
// 4. 循环消费并打印事件，记录最后一条输出消息作为 span 结束信息。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（Runner、消息提取）
// - github.com/cloudwego/eino/adk/prebuilt/planexecute: 规划-执行-重规划框架
// - github.com/cloudwego/eino-examples/adk/common/{prints,trace}: 事件打印、调用链追踪
// - github.com/cloudwego/eino-examples/adk/multiagent/plan-execute-replan/agent: 三个子代理的构建
package main

import (
	"context"
	"log"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/adk/multiagent/plan-execute-replan/agent"
)

func main() {
	ctx := context.Background()

	// 若配置了 COZE 循环上传，则开启 trace
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx)

	// 规划者
	planAgent, err := agent.NewPlanner(ctx)
	if err != nil {
		log.Fatalf("agent.NewPlanner failed, err: %v", err)
	}

	// 执行者
	executeAgent, err := agent.NewExecutor(ctx)
	if err != nil {
		log.Fatalf("agent.NewExecutor failed, err: %v", err)
	}

	// 重规划者
	replanAgent, err := agent.NewReplanAgent(ctx)
	if err != nil {
		log.Fatalf("agent.NewReplanAgent failed, err: %v", err)
	}

	// 组装为"规划-执行-重规划"入口代理
	entryAgent, err := planexecute.New(ctx, &planexecute.Config{
		Planner:       planAgent,
		Executor:      executeAgent,
		Replanner:     replanAgent,
		MaxIterations: 20, // 最多 20 次规划-执行循环
	})
	if err != nil {
		log.Fatalf("NewPlanExecuteAgent failed, err: %v", err)
	}

	r := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent: entryAgent,
	})

	// 用户请求（信息不完整，会触发澄清工具）
	query := `Plan a 3-day trip to Beijing in Next Month. I need flights from New York, hotel recommendations, and must-see attractions.
Today is 2025-09-09.`
	ctx, endSpanFn := startSpanFn(ctx, "plan-execute-replan", query)
	iter := r.Query(ctx, query)
	// 消费全部事件：打印事件，记录最后一条助手输出消息
	var lastMessage adk.Message
	for {
		event, ok := iter.Next()
		if !ok {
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
