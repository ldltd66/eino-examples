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

// 本示例演示了如何使用 JSON Schema 定义工具的参数结构，并将其转换为 Eino 的 ToolInfo。
// 这种方式适合从现有的 JSON Schema API 定义中创建工具信息，
// 例如从 OpenAPI/Swagger 规范中提取的参数定义。
//
// 核心功能：
//   - 使用 jsonschema.Schema 定义参数的结构和类型
//   - 使用 orderedmap 保持参数的顺序
//   - 使用 schema.NewParamsOneOfByJSONSchema 将 JSON Schema 转换为 ToolInfo 的参数定义
package main

import (
	"fmt"

	"github.com/davecgh/go-spew/spew"
	"github.com/eino-contrib/jsonschema"
	orderedmap "github.com/wk8/go-ordered-map/v2"

	"github.com/cloudwego/eino/schema"
)

func main() {
	// 调用示例函数，展示 JSON Schema 到 ToolInfo 的转换
	JSONSchemaToToolInfo()
}

// JSONSchemaToToolInfo 演示了如何将 JSON Schema 定义转换为 Eino 的 ToolInfo。
// ToolInfo 包含工具的名称、描述和参数定义，供模型在工具调用时使用。
func JSONSchemaToToolInfo() {
	// 创建 JSON Schema 定义
	// 定义一个 Object 类型的参数结构，包含两个属性：
	//   - title：字符串类型，必需字段
	//   - completed：布尔类型，可选字段
	js := &jsonschema.Schema{
		Type:     string(schema.Object),
		Required: []string{"title"}, // title 是必需字段
		Properties: orderedmap.New[string, *jsonschema.Schema](
			orderedmap.WithInitialData[string, *jsonschema.Schema](
				orderedmap.Pair[string, *jsonschema.Schema]{
					Key: "title", // 字符串类型的 title 属性
					Value: &jsonschema.Schema{
						Type: string(schema.String),
					},
				},
				orderedmap.Pair[string, *jsonschema.Schema]{
					Key: "completed", // 布尔类型的 completed 属性
					Value: &jsonschema.Schema{
						Type: string(schema.Boolean),
					},
				},
			),
		),
	}

	// 创建 ToolInfo 结构体
	// 使用 schema.NewParamsOneOfByJSONSchema 将 JSON Schema 转换为参数定义
	toolInfo := schema.ToolInfo{
		Name:        "todo_manager",                        // 工具名称
		Desc:        "manage todo list",                    // 工具描述
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(js), // JSON Schema 参数定义
	}

	// 输出工具信息
	fmt.Printf("\n=========tool from api path=========\n")
	spew.Dump(toolInfo)
}
