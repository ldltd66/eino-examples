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

// 本示例演示了如何使用 Eino 的 TextParser 来解析纯文本内容。
// TextParser 是最简单的文档解析器，将输入的 io.Reader 直接读取并转换为 Document 切片。
// 适用于处理纯文本格式的文档内容。
package main

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/components/document/parser"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 创建上下文对象，用于传递请求级信息和控制请求生命周期
	ctx := context.Background()

	// 创建 TextParser 实例
	// TextParser 实现了 parser.Parser 接口，用于解析纯文本内容
	textParser := parser.TextParser{}

	// 调用 Parse 方法解析文本内容
	// 参数：
	//   - ctx：上下文对象
	//   - strings.NewReader("hello world")：io.Reader 接口，提供要解析的文本内容
	//
	// 返回值：
	//   - docs：解析后的 Document 切片，每个 Document 包含解析出的内容
	//   - err：错误信息
	docs, err := textParser.Parse(ctx, strings.NewReader("hello world"))
	if err != nil {
		logs.Errorf("TextParser{}.Parse failed, err=%v", err)
		return
	}

	// 输出解析后的文档内容
	// docs[0].Content 包含解析出的文本内容
	logs.Infof("text content: %v", docs[0].Content)
}
