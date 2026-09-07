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

// 本文件包含 jsonfix 中间件的单元测试，验证各种 LLM 输出的 JSON 格式异常场景。
package jsonfix

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// echoEndpoint 是一个测试用的端点函数，原样返回工具输入的参数。
func echoEndpoint(_ context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
	return &compose.ToolOutput{Result: in.Arguments}, nil
}

// TestInvokableMiddleware_RepairsJSON 测试 Invokable 中间件修复包含 LLM 标记的 JSON。
// 输入：包含 <|FunctionCallBegin|> 和 <|FunctionCallEnd|> 标记的 JSON
func TestInvokableMiddleware_RepairsJSON(t *testing.T) {
	mw := Invokable
	chained := mw(echoEndpoint)

	input := &compose.ToolInput{
		Name:      "test_tool",
		Arguments: "noise <|FunctionCallBegin|>{\"a\":1}<|FunctionCallEnd|> more",
		CallID:    "id1",
	}

	out, err := chained(context.Background(), input)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	var m map[string]int
	if e := json.Unmarshal([]byte(out.Result), &m); e != nil || m["a"] != 1 {
		t.Fatalf("repair failed: %v %v", out.Result, e)
	}
}

// TestStreamableMiddleware_RepairsJSON 测试 Streamable 中间件修复包含未转义引号的 JSON。
// 输入：值中包含未转义的双引号 "He said "hello" to me"
func TestStreamableMiddleware_RepairsJSON(t *testing.T) {
	mw := Streamable
	var captured string
	next := func(_ context.Context, in *compose.ToolInput) (*compose.StreamToolOutput, error) {
		captured = in.Arguments
		return &compose.StreamToolOutput{Result: schema.StreamReaderFromArray([]string{"ok"})}, nil
	}
	chained := mw(next)
	_, err := chained(context.Background(), &compose.ToolInput{Name: "t", Arguments: "{\"text\": \"He said \"hello\" to me\"}"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	var m map[string]string
	if e := json.Unmarshal([]byte(captured), &m); e != nil || m["text"] != "He said \"hello\" to me" {
		t.Fatalf("repair failed: %v %v", captured, e)
	}
}

// TestInvokableMiddleware_NoChangeForValidJSON 测试合法 JSON 不会被修改。
func TestInvokableMiddleware_NoChangeForValidJSON(t *testing.T) {
	mw := Invokable
	chained := mw(echoEndpoint)

	original := "{\"a\":1}"
	out, err := chained(context.Background(), &compose.ToolInput{Name: "t", Arguments: original})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if out.Result != original {
		t.Fatalf("should not change valid json: got %s", out.Result)
	}
}

// TestInvokableMiddleware_MissingBracesAndUnicode 测试缺失花括号和 Unicode 字符的修复。
func TestInvokableMiddleware_MissingBracesAndUnicode(t *testing.T) {
	mw := Invokable
	chained := mw(echoEndpoint)

	inputs := []string{
		"{\"key\":\"value\"", // missing tail
		"\"key\":\"value\"}", // missing head
		"{\"emoji\": \"😀😎\"}",
		"{\"text\": \"line1\nline2\tTabbed\"}",
	}
	for _, in := range inputs {
		out, err := chained(context.Background(), &compose.ToolInput{Name: "t", Arguments: in})
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		var any map[string]string
		if e := json.Unmarshal([]byte(out.Result), &any); e != nil {
			t.Fatalf("unmarshal failed: %v for %v", e, out.Result)
		}
	}
}

// spyInvokable 是用于测试的间谍工具实现，原样返回输入参数。
type spyInvokable struct{}

// Info 返回工具信息。
func (s *spyInvokable) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: "spy", Desc: ""}, nil
}

// InvokableRun 执行工具调用，原样返回输入参数。
func (s *spyInvokable) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	return argumentsInJSON, nil
}

// TestToolsNodeMiddleware_RepairsInvokable 测试在 ToolsNode 中使用中间件修复包含未转义引号的 JSON。
func TestToolsNodeMiddleware_RepairsInvokable(t *testing.T) {
	tn, err := compose.NewToolNode(context.Background(), &compose.ToolsNodeConfig{
		Tools:               []tool.BaseTool{&spyInvokable{}},
		ToolCallMiddlewares: []compose.ToolMiddleware{Middleware()},
	})
	if err != nil {
		t.Fatalf("new tools node err: %v", err)
	}
	msg := schema.AssistantMessage("", nil)
	msg.ToolCalls = []schema.ToolCall{{
		ID:       "1",
		Function: schema.FunctionCall{Name: "spy", Arguments: "garbage {\"x\": \"a \"quote\" b\"} tail"},
	}}
	outs, err := tn.Invoke(context.Background(), msg)
	if err != nil {
		t.Fatalf("invoke err: %v", err)
	}
	if len(outs) != 1 {
		t.Fatalf("unexpected outs: %d", len(outs))
	}
	var m map[string]string
	if e := json.Unmarshal([]byte(outs[0].Content), &m); e != nil || m["x"] != "a \"quote\" b" {
		t.Fatalf("repair failed: %v %v", outs[0].Content, e)
	}
}

// TestInvokableMiddleware_UnescapedBackslashesAndSingleQuotesAndTrailingComma
// 测试反斜杠未转义、单引号、尾随逗号等常见 LLM 输出异常。
func TestInvokableMiddleware_UnescapedBackslashesAndSingleQuotesAndTrailingComma(t *testing.T) {
	mw := Invokable
	chained := mw(echoEndpoint)

	cases := []string{
		// unescaped backslashes in Windows path
		"{\"path\": \"C:\\Users\\name\\file.txt\"}",
		// single-quoted JSON
		"{'a': 'b'}",
		// trailing comma
		"{\"a\": 1, \"b\": 2, }",
	}

	for _, in := range cases {
		out, err := chained(context.Background(), &compose.ToolInput{Name: "t", Arguments: in})
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		var any map[string]any
		if e := json.Unmarshal([]byte(out.Result), &any); e != nil {
			t.Fatalf("unmarshal failed: %v for %v", e, out.Result)
		}
	}
}

// TestInvokableMiddleware_RawQuotesInsideStringValue 测试值中包含原始引号的修复。
func TestInvokableMiddleware_RawQuotesInsideStringValue(t *testing.T) {
	mw := Invokable
	chained := mw(echoEndpoint)

	// invalid JSON: raw quotes inside value
	in := "{\"a\":\"b\"1\"\"}"
	out, err := chained(context.Background(), &compose.ToolInput{Name: "t", Arguments: in})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	var m map[string]string
	if e := json.Unmarshal([]byte(out.Result), &m); e != nil {
		t.Fatalf("unmarshal failed: %v for %v", e, out.Result)
	}
	v := m["a"]
	if v == "" || v[0] != 'b' {
		t.Fatalf("unexpected repaired value: %q", v)
	}
}
