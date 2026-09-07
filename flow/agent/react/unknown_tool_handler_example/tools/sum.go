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

// Package tools 提供了未知工具处理器示例中的合法工具：sum（两个整数相加）。
package tools

import (
	"context"
	"encoding/json"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// SumTool 是一个实现两数相加功能的工具。
type SumTool struct{}

// SumToolFn 创建并返回一个 SumTool 实例。
// 返回值: 具备求和能力的 tool.InvokableTool
func SumToolFn() tool.InvokableTool { return &SumTool{} }

// Info 返回该工具的描述信息（供大模型理解工具的用途和参数）。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *schema.ToolInfo: 工具元信息，包含 a、b 两个必填数值参数
//   - error: 错误信息
func (t *SumTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "sum",
		Desc: "Add two integers",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"a": {Type: "number", Desc: "first operand", Required: true},
			"b": {Type: "number", Desc: "second operand", Required: true},
		}),
	}, nil
}

// InvokableRun 是求和工具的执行逻辑。
// 流程：解析 JSON 参数 -> 计算两数之和 -> 将结果序列化为 JSON 返回。
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: 大模型生成的 JSON 格式参数，包含 a 和 b
//   - opts: 工具调用选项
//
// 返回值:
//   - string: JSON 格式的求和结果，如 {"sum":3}
//   - error: 参数解析或序列化失败时返回错误
func (t *SumTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	// 匿名结构体用于解析参数 a 和 b
	var p struct {
		A int `json:"a"`
		B int `json:"b"`
	}
	// 解析 JSON 参数
	if err := json.Unmarshal([]byte(argumentsInJSON), &p); err != nil {
		return "", err
	}
	// 计算结果并以 JSON 形式返回，使用键 "sum" 使大模型更容易理解
	res := map[string]int{"sum": p.A + p.B}
	b, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
