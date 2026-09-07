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

// 本示例演示了如何使用 Eino 的 ExtParser（扩展解析器）来处理多种格式的文档。
// ExtParser 可以根据文件扩展名自动选择合适的解析器，实现对 HTML、PDF、纯文本等多种格式的统一解析。
//
// 核心功能：
//   - 注册多种格式的解析器（如 HTML、PDF）
//   - 设置默认解析器（FallbackParser）处理未知格式
//   - 通过 URI 中的文件扩展名自动选择解析器
//   - 支持附加元数据（ExtraMeta）传递额外信息
package main

import (
	"context"
	"os"

	"github.com/cloudwego/eino-ext/components/document/parser/html"
	"github.com/cloudwego/eino-ext/components/document/parser/pdf"
	"github.com/cloudwego/eino/components/document/parser"

	"github.com/cloudwego/eino-examples/internal/gptr"
	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	ctx := context.Background()

	// 创建纯文本解析器，作为 FallbackParser 使用
	// 当文件扩展名未匹配到已注册的解析器时，使用此解析器处理
	textParser := parser.TextParser{}

	// 创建 HTML 解析器
	// Config.Selector 指定 CSS 选择器，用于提取 HTML 中特定元素的内容
	// gptr.Of("body") 创建一个指向 "body" 字符串的指针
	htmlParser, err := html.NewParser(ctx, &html.Config{
		Selector: gptr.Of("body"), // 提取 HTML 的 <body> 标签内容
	})
	if err != nil {
		logs.Errorf("html.NewParser failed, err=%v", err)
		return
	}

	// 创建 PDF 解析器，使用默认配置
	pdfParser, err := pdf.NewPDFParser(ctx, &pdf.Config{})
	if err != nil {
		logs.Errorf("pdf.NewPDFParser failed, err=%v", err)
		return
	}

	// 创建扩展解析器
	// ExtParserConfig 配置说明：
	//   - Parsers：注册特定扩展名对应的解析器映射表
	//   - FallbackParser：默认解析器，用于处理未注册扩展名的文件
	extParser, err := parser.NewExtParser(ctx, &parser.ExtParserConfig{
		// 注册特定扩展名的解析器 - 按文件扩展名自动路由到对应解析器
		Parsers: map[string]parser.Parser{
			".html": htmlParser, // .html 文件使用 HTML 解析器
			".pdf":  pdfParser,  // .pdf 文件使用 PDF 解析器
		},
		// 设置默认解析器，用于处理未知格式的文件
		FallbackParser: textParser,
	})
	if err != nil {
		return
	}

	// 打开要解析的文件
	filePath := "./testdata/test.html"
	file, err := os.Open(filePath)
	if err != nil {
		logs.Errorf("os.Open failed, file=%v, err=%v", filePath, err)
		return
	}

	// 使用扩展解析器解析文件
	// 通过 parser.WithURI 传递文件路径，ExtParser 会根据扩展名选择合适的解析器
	// 通过 parser.WithExtraMeta 附加自定义元数据
	docs, err := extParser.Parse(ctx, file,
		// 必须提供 URI，ExtParser 根据 URI 中的文件扩展名选择正确的解析器
		parser.WithURI(filePath),
		// 附加额外元数据，这些元数据会存储在解析后的 Document 中
		parser.WithExtraMeta(map[string]any{
			"source": "local",
		}),
	)
	if err != nil {
		logs.Errorf("extParser.Parse, err=%v", err)
		return
	}

	// 输出解析后的所有文档内容
	for idx, doc := range docs {
		logs.Infof("doc_%v content: %v", idx, doc.Content)
	}
}
