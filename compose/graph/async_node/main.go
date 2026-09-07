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

// 本文件演示 eino Graph 中异步 Lambda 节点的用法（graph/async_node 示例）。
//
// 本示例展示两种异步节点的实现方式：
//   - 场景1：异步可调用节点（InvokableLambda）
//     启动一个长时间运行的后台任务，通过 channel 等待结果
//   - 场景2：异步可流式节点（StreamableLambda）
//     接收一个实时流式数据源，通过 StreamReaderWithConvert 转换每个元素
//
// 执行流程：
//
//	START → async_invokable(后台报表生成) → async_streamable(实时转写) → END
//
// 底层依赖 service.go 中的两个模拟服务：
//   - generateReport：模拟耗时 2 秒的报表生成任务
//   - transcribeLive：模拟逐步输出的实时转写服务
package main

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/internal/logs"
)

// main 构建并运行一个包含异步节点的 Graph。
//
// 有两个场景：
//   - 场景1（Invoke）：后台生成报表 URL
//   - 场景2（Stream）：实时转写并转换（转大写）文本
func main() {
	ctx := context.Background()

	// ========== 创建 Graph ==========
	// 输入类型：string（待处理的内容）
	// 输出类型：string（处理后的结果）
	g := compose.NewGraph[string, string]()

	// ========== 场景1：异步可调用节点 ==========
	// async_invokable：启动后台报表生成任务，通过 channel 等待结果。
	// 关键点：
	//   - 使用带缓冲的 channel（缓冲 1）避免阻塞
	//   - 在 goroutine 中启动后台任务
	//   - 使用 select 同时监听结果 channel 和上下文取消
	inv := compose.InvokableLambda(func(ctx context.Context, in string) (string, error) {
		notify := make(chan reportResult, 1) // 带缓冲的结果通道
		logs.Infof("async_invokable: start report job with input=%q", in)
		go generateReport(ctx, in, notify) // 启动后台任务

		logs.Infof("async_invokable: waiting on reportResult notification")
		select {
		case r := <-notify:
			// 收到后台任务的结果（报表 URL 或错误）
			return r.url, r.err
		case <-ctx.Done():
			// 上下文被取消（超时或主动取消）
			return "", ctx.Err()
		}
	})

	// ========== 场景2：异步可流式节点 ==========
	// async_streamable：消费实时转写流，并将每个词转换为大写。
	// 关键点：
	//   - 使用 StreamableLambda 声明流式节点
	//   - 内部通过 transcribeLive 获取实时数据流（goroutine 中逐步发送）
	//   - 使用 StreamReaderWithConvert 对每个元素进行转换
	str := compose.StreamableLambda(func(ctx context.Context, in string) (*schema.StreamReader[string], error) {
		logs.Infof("async_streamable: start transcription stream with input=%q", in)
		upstream := transcribeLive(ctx, in) // 获取上游流
		converted := schema.StreamReaderWithConvert(upstream, func(tok string) (string, error) {
			// 转换函数：跳过空 token，否则转大写
			if tok == "" {
				return tok, errors.New("empty token")
			}
			return strings.ToUpper(tok), nil
		})
		logs.Infof("async_streamable: waiting on upstream tokens via StreamReaderWithConvert")
		return converted, nil
	})

	// ========== 添加节点并连接 ==========
	_ = g.AddLambdaNode("async_invokable", inv)  // 异步可调用节点
	_ = g.AddLambdaNode("async_streamable", str) // 异步可流式节点

	_ = g.AddEdge(compose.START, "async_invokable")      // 入口 → 报表生成
	_ = g.AddEdge("async_invokable", "async_streamable") // 报表 → 转写（注意：Stream 模式下上游输出会变为流）
	_ = g.AddEdge("async_streamable", compose.END)       // 转写 → 出口

	// ========== 编译 Graph ==========
	run, err := g.Compile(ctx)
	if err != nil {
		logs.Errorf("compile error: %v", err)
		return
	}

	// ========== 场景1调用：Invoke（报表生成）==========
	out, err := run.Invoke(ctx, "Quarterly Sales Report")
	if err != nil {
		logs.Errorf("invoke error: %v", err)
	} else {
		logs.Infof("report url: %s", out)
	}

	// ========== 场景2调用：Stream（实时转写）==========
	stream, err := run.Stream(ctx, "hello world from async node")
	if err != nil {
		logs.Errorf("stream error: %v", err)
		return
	}

	// 逐段读取流式结果
	for {
		chunk, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break // 流结束
			}
			logs.Tokenf("recv error: %v", err)
			break
		}
		logs.Tokenf("%s", chunk)
	}
	stream.Close()
}
