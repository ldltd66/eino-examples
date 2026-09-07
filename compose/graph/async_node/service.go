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

// 本文件实现了 async_node 示例的服务端逻辑（模拟外部服务）。
//
// 包含两个模拟的异步服务：
//   - generateReport：模拟长时间运行的报表生成任务
//     通过 channel 通知结果，模拟异步回调模式
//   - transcribeLive：模拟实时转写服务
//     通过 StreamReader 逐步输出识别到的词语，模拟流式数据
//
// 这些服务在 main.go 中被包装为 eino 的异步 Lambda 节点。
package main

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

// generateReport 模拟一个长时间运行的后台报表生成任务。
// 通过 notify channel 发送最终的报表 URL 或错误信息。
//
// 参数：
//   - ctx：上下文，用于取消任务
//   - content：报表内容文本
//   - notify：通知 channel，用于发送结果
//
// 行为：
//   - 如果上下文被取消 → 发送取消错误
//   - 如果内容包含 "error"（不区分大小写）→ 发送生成失败错误
//   - 否则等待 2 秒（模拟耗时）→ 发送生成的报表 URL
func generateReport(ctx context.Context, content string, notify chan<- reportResult) {
	select {
	case <-ctx.Done():
		// 上下文被取消（如调用方超时或主动取消）
		notify <- reportResult{"", ctx.Err()}
		close(notify)
		return
	case <-time.After(2 * time.Second):
		// 模拟 2 秒的处理时间
		if strings.Contains(strings.ToLower(content), "error") {
			// 演示错误场景：内容包含 "error" 时生成失败
			notify <- reportResult{"", errors.New("report generation failed")}
			close(notify)
			return
		}
		// 生成报表 URL，将空格替换为连字符
		url := "https://example.com/report/" + strings.ReplaceAll(strings.ToLower(content), " ", "-")
		notify <- reportResult{url, nil}
		close(notify)
		return
	}
}

// transcribeLive 模拟一个实时转写服务，随时间逐步输出识别到的词语。
// 为了演示，当遇到 "error" 这个词时会在流中发送一个错误。
//
// 参数：
//   - ctx：上下文，用于取消任务
//   - phrase：要转写的短语
//
// 返回：一个 StreamReader，通过 Recv() 逐词读取转写结果
func transcribeLive(ctx context.Context, phrase string) *schema.StreamReader[string] {
	// 创建管道：写端在 goroutine 中发送数据，读端返回给调用方
	// 缓冲大小设置为字符串的 UTF-8 字符数
	sr, sw := schema.Pipe[string](utf8.RuneCountInString(phrase))

	go func() {
		defer sw.Close()

		// 按空格、连字符、斜杠分割短语
		splitter := func(r rune) bool { return r == ' ' || r == '-' || r == '/' }
		for _, w := range strings.FieldsFunc(phrase, splitter) {
			// 检查上下文是否取消
			select {
			case <-ctx.Done():
				sw.Send("", ctx.Err())
				return
			default:
			}

			// 模拟遇到 "error" 时的转写错误
			if strings.EqualFold(w, "error") {
				sw.Send("", errors.New("transcription stream error"))
				return
			}

			// 发送一个词语，并等待 300ms 模拟实时转写
			sw.Send(w, nil)
			time.Sleep(300 * time.Millisecond)
		}
	}()

	return sr
}

// reportResult 是报表生成任务的结果结构体
type reportResult struct {
	url string // 生成的报表 URL（成功时）
	err error  // 错误信息（失败时）
}
