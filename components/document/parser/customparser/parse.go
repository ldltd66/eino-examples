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

// 本示例演示了如何使用自定义的文档解析器（CustomParser）。
// CustomParser 展示了如何实现 parser.Parser 接口，包括：
//   - 定义自定义选项（Options）和选项函数
//   - 使用 parser.WrapImplSpecificOptFn 封装自定义选项
//   - 使用 parser.GetCommonOptions 和 parser.GetImplSpecificOptions 处理选项
//   - 实现 Parse 方法完成实际的解析逻辑
package main

import (
	"context"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 创建上下文对象
	ctx := context.Background()

	// 创建自定义解析器实例
	// Config 包含解析器的默认配置：
	//   - DefaultEncoding：默认编码格式
	//   - DefaultMaxSize：默认最大处理大小（字节）
	customParser, err := NewCustomParser(&Config{
		DefaultEncoding: "default",
		DefaultMaxSize:  1024,
	})
	if err != nil {
		logs.Errorf("NewCustomParser failed, err=%v", err)
		return
	}

	// 使用自定义选项调用 Parse 方法
	// WithMaxSize(2048) 覆盖默认的 MaxSize 配置
	docs, err := customParser.Parse(ctx, nil,
		WithMaxSize(2048), // 使用自定义选项，将 MaxSize 设置为 2048
	)
	if err != nil {
		logs.Errorf("customParser.Parse, err=%v", err)
		return
	}

	// 输出解析后的所有文档内容
	for idx, doc := range docs {
		logs.Infof("doc_%v content: %v", idx, doc.Content)
	}
}
