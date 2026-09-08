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
// 本文件提供一系列通用工具函数：
// - NewPanicErr/PtrOf/ToJSONString/GetCurrentTime：通用辅助；
// - FormatInput/FormatExecutedSteps/FormatCommandOutput：格式化消息、执行步骤与命令输出；
// - RepairJSON：修复模型输出的非法 JSON（去除函数调用标记后重试修复）；
// - GetSessionValue：从会话中读取值并断言为指定类型 T；
// - TaskGroup：并发任务组接口封装。
package utils

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"
	"github.com/kaptinlin/jsonrepair"
)

// panicErr 封装 panic 信息与堆栈，实现 error 接口。
type panicErr struct {
	info  any
	stack []byte
}

// Error 返回 panic 错误信息与堆栈。
func (p *panicErr) Error() string {
	return fmt.Sprintf("panic error: %v, \nstack: %s", p.info, string(p.stack))
}

// NewPanicErr creates a new panic error.
// panicErr is a wrapper of panic info and stack trace.
// it implements the error interface, can print error message of info and stack trace.
func NewPanicErr(info any, stack []byte) error {
	return &panicErr{
		info:  info,
		stack: stack,
	}
}

// PtrOf 返回任意值的指针。
func PtrOf[T any](v T) *T {
	return &v
}

// FormatInput 将一组消息内容拼接为文本。
func FormatInput(input []adk.Message) string {
	var sb strings.Builder
	for _, msg := range input {
		sb.WriteString(msg.Content)
		sb.WriteString("\n")
	}

	return sb.String()
}

// TaskGroup 定义并发任务组接口。
type TaskGroup interface {
	Go(f func() error)
	Wait() error
}

// ToJSONString 将任意值序列化为 JSON 字符串。
func ToJSONString(v interface{}) string {
	str, _ := sonic.MarshalString(v)
	return str
}

// GetCurrentTime 返回上海时区的当前时间字符串。
func GetCurrentTime() string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		// 出现错误时 fallback 到本地时间
		return time.Now().Format("2006-01-02 15:04:05 MST")
	}
	return time.Now().In(loc).Format("2006-01-02 15:04:05 MST")
}

// RepairJSON 修复模型输出的非法 JSON（去除函数调用前后缀标记后用 jsonrepair 修复）。
func RepairJSON(input string) string {
	input = strings.TrimPrefix(input, "<|FunctionCallBegin|>")
	input = strings.TrimSuffix(input, "<|FunctionCallEnd|>")
	input = strings.TrimPrefix(input, "<think>")
	output, err := jsonrepair.JSONRepair(input)
	if err != nil {
		return input
	}

	return output
}

// GetSessionValue 从会话中读取指定键的值并断言为类型 T。
func GetSessionValue[T any](ctx context.Context, key string) (T, bool) {
	v, ok := adk.GetSessionValue(ctx, key)
	if !ok {
		var zero T
		return zero, false
	}
	t, ok := v.(T)
	if !ok {
		var zero T
		return zero, false
	}

	return t, true
}

// FormatExecutedSteps 将已执行的步骤列表格式化为文本。
func FormatExecutedSteps(in []planexecute.ExecutedStep) string {
	var sb strings.Builder
	for idx, m := range in {
		_, _ = fmt.Fprintf(&sb, "## %d. Step: %v\n  Result: %v\n\n", idx+1, m.Step, m.Result)
	}
	return sb.String()
}

// FormatCommandOutput 将命令输出格式化为文本（stdout/stderr）。
func FormatCommandOutput(output *commandline.CommandOutput) string {
	return fmt.Sprintf("---\nstdout:%v\n---\nstderr:%v\n---", output.Stdout, output.Stderr)
}
