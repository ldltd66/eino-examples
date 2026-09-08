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
// 本文件提供 deep 代理场景的通用辅助函数：
// - NewPanicErr / panicErr：将 panic 信息与堆栈包装为 error 类型；
// - PtrOf[T]：返回泛型值的指针（方便构造指针字段）；
// - FormatInput：把 ADK 消息列表拼接为单一字符串；
// - ToJSONString：将任意对象序列化为 JSON 字符串；
// - GetCurrentTime：返回 Asia/Shanghai 时区的当前时间字符串；
// - RepairJSON：修复模型输出中的非法 JSON（去除 FunctionCall 标记、<think> 标签等）；
// - GetSessionValue[T]：从 ADK session 中读取并断言为泛型类型；
// - FormatExecutedSteps：把已执行步骤格式化为编号列表；
// - FormatCommandOutput：格式化命令执行的 stdout/stderr。
//
// 依赖关系：
// - github.com/bytedance/sonic: 高性能 JSON 序列化
// - github.com/cloudwego/eino-ext/components/tool/commandline: CommandOutput 格式化
// - github.com/cloudwego/eino/adk、adk/prebuilt/planexecute: session 与已执行步骤类型
// - github.com/kaptinlin/jsonrepair: JSON 修复库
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

// panicErr 将 panic 信息与堆栈包装为 error 类型
type panicErr struct {
	info  any
	stack []byte
}

// Error 实现 error 接口，返回 panic 信息与堆栈
func (p *panicErr) Error() string {
	return fmt.Sprintf("panic error: %v, \nstack: %s", p.info, string(p.stack))
}

// NewPanicErr 创建 panic 错误：将 panic 信息与堆栈包装为 error
func NewPanicErr(info any, stack []byte) error {
	return &panicErr{
		info:  info,
		stack: stack,
	}
}

// PtrOf 返回泛型值的指针（便于构造结构体指针字段）
func PtrOf[T any](v T) *T {
	return &v
}

// FormatInput 把 ADK 消息列表的文本内容拼接为单一字符串（以换行分隔）
func FormatInput(input []adk.Message) string {
	var sb strings.Builder
	for _, msg := range input {
		sb.WriteString(msg.Content)
		sb.WriteString("\n")
	}

	return sb.String()
}

// TaskGroup 简单的任务组接口（与 errgroup 功能类似）
type TaskGroup interface {
	Go(f func() error)
	Wait() error
}

// ToJSONString 将任意对象序列化为 JSON 字符串
func ToJSONString(v interface{}) string {
	str, _ := sonic.MarshalString(v)
	return str
}

// GetCurrentTime 返回 Asia/Shanghai 时区的当前时间字符串（格式："2006-01-02 15:04:05 MST"）
func GetCurrentTime() string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		// 出现错误时 fallback 到本地时间
		return time.Now().Format("2006-01-02 15:04:05 MST")
	}
	return time.Now().In(loc).Format("2006-01-02 15:04:05 MST")
}

// RepairJSON 修复模型输出中的非法 JSON：
// 去除 FunctionCallBegin/End 标记、<think> 标签，然后用 jsonrepair 修复。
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

// GetSessionValue 从 ADK session 中读取指定键并断言为泛型类型 T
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

// FormatExecutedSteps 把已执行步骤格式化为编号列表（供提示词使用）
func FormatExecutedSteps(in []planexecute.ExecutedStep) string {
	var sb strings.Builder
	for idx, m := range in {
		_, _ = fmt.Fprintf(&sb, "## %d. Step: %v\n  Result: %v\n\n", idx+1, m.Step, m.Result)
	}
	return sb.String()
}

// FormatCommandOutput 格式化命令执行的 stdout/stderr
func FormatCommandOutput(output *commandline.CommandOutput) string {
	return fmt.Sprintf("---\nstdout:%v\n---\nstderr:%v\n---", output.Stdout, output.Stderr)
}
