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

// 本文件实现了自定义的文档解析器（CustomParser），展示了如何：
//   - 定义自定义选项结构体和选项函数
//   - 使用 parser.WrapImplSpecificOptFn 将自定义选项封装为 parser.Option
//   - 实现 parser.Parser 接口的 Parse 方法
//   - 使用 parser.GetCommonOptions 和 parser.GetImplSpecificOptions 处理选项
//
// 这是创建自定义文档解析器的参考模板。
package main

import (
	"context"
	"io"

	"github.com/cloudwego/eino/components/document/parser"
	"github.com/cloudwego/eino/schema"
)

// options 是自定义选项结构体，包含解析器特有的配置参数。
// 这些参数通过 Option 函数模式进行设置。
type options struct {
	Encoding string // 编码格式，如 "utf-8"、"gbk" 等
	MaxSize  int64  // 最大处理大小（字节），超过此大小的内容可能被截断
}

// WithEncoding 创建一个设置编码格式的 parser.Option。
// 使用 parser.WrapImplSpecificOptFn 将自定义选项函数封装为 Eino 标准的 Option 类型。
// 参数：
//   - encoding：编码格式字符串
//
// 返回值：
//   - parser.Option：Eino 标准的解析器选项
func WithEncoding(encoding string) parser.Option {
	return parser.WrapImplSpecificOptFn(func(o *options) {
		o.Encoding = encoding
	})
}

// WithMaxSize 创建一个设置最大处理大小的 parser.Option。
// 使用 parser.WrapImplSpecificOptFn 将自定义选项函数封装为 Eino 标准的 Option 类型。
// 参数：
//   - size：最大处理大小（字节）
//
// 返回值：
//   - parser.Option：Eino 标准的解析器选项
func WithMaxSize(size int64) parser.Option {
	return parser.WrapImplSpecificOptFn(func(o *options) {
		o.MaxSize = size
	})
}

// Config 是解析器的初始化配置，包含默认值。
// 在创建解析器实例时使用，这些值作为未指定选项时的默认值。
type Config struct {
	DefaultEncoding string // 默认编码格式
	DefaultMaxSize  int64  // 默认最大处理大小（字节）
}

// CustomParser 是自定义的文档解析器，实现了 parser.Parser 接口。
// 它使用 Config 中的默认值，并支持通过 Option 在每次调用时覆盖这些值。
type CustomParser struct {
	defaultEncoding string // 默认编码格式
	defaultMaxSize  int64  // 默认最大处理大小（字节）
}

// NewCustomParser 创建一个新的 CustomParser 实例。
// 参数：
//   - config：解析器配置，提供默认编码和最大大小等配置值
//
// 返回值：
//   - *CustomParser：创建的解析器实例
//   - err：错误信息（当前实现始终返回 nil）
func NewCustomParser(config *Config) (*CustomParser, error) {
	return &CustomParser{
		defaultEncoding: config.DefaultEncoding,
		defaultMaxSize:  config.DefaultMaxSize,
	}, nil
}

// Parse 实现 parser.Parser 接口，执行实际的文档解析逻辑。
//
// 解析流程：
//  1. 使用 parser.GetCommonOptions 提取 Eino 框架的通用选项（如 URI、ExtraMeta 等）
//  2. 使用 parser.GetImplSpecificOptions 提取自定义选项，并与默认值合并
//  3. 执行实际的解析逻辑（当前示例返回固定的 "Hello World" 内容）
//
// 参数：
//   - ctx：上下文对象，用于传递请求级信息和控制请求生命周期
//   - reader：io.Reader 接口，提供要解析的文档内容（可为 nil）
//   - opts：可选参数列表，包含通用选项和自定义选项
//
// 返回值：
//   - []*schema.Document：解析后的文档切片，每个 Document 包含解析出的内容
//   - err：错误信息
func (p *CustomParser) Parse(ctx context.Context, reader io.Reader, opts ...parser.Option) ([]*schema.Document, error) {
	// 1. 处理通用选项 - 提取 Eino 框架定义的标准选项（如 URI、ExtraMeta 等）
	// parser.GetCommonOptions 会从 opts 中提取并返回 parser.Options 结构体
	commonOpts := parser.GetCommonOptions(&parser.Options{}, opts...)
	_ = commonOpts

	// 2. 处理特定选项 - 提取自定义选项，并用调用时提供的值覆盖默认值
	// 首先使用默认值创建 options，然后用 parser.GetImplSpecificOptions 合并调用方提供的选项
	myOpts := &options{
		Encoding: p.defaultEncoding, // 使用解析器实例的默认编码
		MaxSize:  p.defaultMaxSize,  // 使用解析器实例的默认最大大小
	}
	myOpts = parser.GetImplSpecificOptions(myOpts, opts...) // 合并调用方提供的自定义选项
	_ = myOpts

	// 3. 实现解析逻辑
	// 这里是实际的文档解析代码，根据 reader 中的内容生成 Document 切片
	// 当前示例返回一个包含固定内容的 Document

	return []*schema.Document{{
		Content: "Hello World", // 解析出的文档内容
	}}, nil
}
