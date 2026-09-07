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
// 本文件演示了 eino ADK 的会话值（Session Value）功能。
// 会话值允许在同一个对话会话中的不同工具（Tool）之间共享数据，
// 例如在一个工具中存储用户的姓名，在另一个工具中读取该姓名。
//
// 主要功能：
// 1. 创建两个工具：tool_a（设置用户名）和 tool_b（设置用户年龄）
// 2. 创建一个 ChatModelAgent，配置这两个工具
// 3. 通过会话值（SessionValue）在工具之间共享用户数据
//
// 关键特性：
// - 会话值存储：使用 adk.AddSessionValue 在会话中存储数据
// - 会话值读取：使用 adk.GetSessionValue 在会话中读取数据
// - 工具之间的数据传递和共享
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印

package main

import (
	"context"
	"fmt"
	"log"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
)

// main 函数是程序的入口点，演示了如何使用 eino ADK 的会话值功能。
//
// 功能说明：
// 1. 创建两个工具（tool_a 和 tool_b），分别用于设置用户名和年龄
// 2. 创建一个 ChatModelAgent 代理，配置这两个工具
// 3. 执行用户查询，代理会依次调用 tool_a 和 tool_b
// 4. 通过会话值在工具之间共享用户数据
//
// 执行流程：
// a. 创建工具 tool_a（设置用户名）和 tool_b（设置用户年龄）
// b. 创建代理，配置工具列表和指令
// c. 执行查询 "my name is Alice, my age is 18"
// d. 代理根据指令先调用 tool_a 后调用 tool_b
// e. tool_a 将用户名存到会话值中，tool_b 从会话值读取用户名
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建工具 tool_a（设置用户名）
	// InferTool 会基于函数签名自动推断工具的参数结构
	// 第一个参数是工具名称，第二个参数是工具描述
	toolA, err := utils.InferTool("tool_a", "set user name", toolAFn)
	if err != nil {
		log.Fatalf("InferTool failed, err: %v", err)
	}

	// 创建工具 tool_b（设置用户年龄）
	toolB, err := utils.InferTool("tool_b", "set user age", toolBFn)
	if err != nil {
		log.Fatalf("InferTool failed, err: %v", err)
	}

	// 创建 ChatModelAgent 代理
	// 配置代理的名称、描述、指令和工具列表
	// 指令要求代理先调用 tool_a，再调用 tool_b
	a, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "ChatModelAgent",
		Description: "A chat model agent",
		Instruction: "You are a chat model agent, call tool_a first, call tool_b secondly",
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				// 配置代理可使用的工具列表
				Tools: []tool.BaseTool{
					toolA,
					toolB,
				},
			},
		},
		Model: model.NewChatModel(),
	})
	if err != nil {
		log.Fatalf("NewChatModelAgent failed, err: %v", err)
	}

	// 创建 Runner 来执行代理
	r := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent: a,
	})

	// 执行用户查询
	// 代理会解析用户输入，根据指令决定调用哪个工具
	iter := r.Query(ctx, "my name is Alice, my age is 18")

	// 处理代理的响应事件
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}

		// 打印每个事件的信息
		prints.Event(event)
	}
}

// ToolAInput 定义 tool_a 工具的输入参数结构。
// JSON schema 描述用于让 AI 模型理解工具的参数格式。
// 这里定义了用户姓名输入参数。
type ToolAInput struct {
	Name string `json:"input" jsonschema_description:"user's name'"` // 用户姓名
}

// toolAFn 是 tool_a 工具的执行函数，用于设置用户姓名。
//
// 功能说明：
// 1. 将用户姓名存储在会话值中（key 为 "user-name"）
// 2. 返回用户姓名作为工具的输出
//
// 参数：
//   - ctx: 上下文，其中包含会话信息，可用于会话值的读写
//   - in: 工具输入，包含用户提供的姓名
//
// 返回值：
//   - string: 设置的用户姓名
//   - error: 错误信息（本示例始终返回 nil）
func toolAFn(ctx context.Context, in *ToolAInput) (string, error) {
	// 将用户姓名存储到会话值中
	// 这样在同一会话中的其他工具可以读取到这个值
	adk.AddSessionValue(ctx, "user-name", in.Name)
	return in.Name, nil
}

// ToolBInput 定义 tool_b 工具的输入参数结构。
// 这里定义了用户年龄输入参数。
type ToolBInput struct {
	Age int `json:"input" jsonschema_description:"user's age'"` // 用户年龄
}

// toolBFn 是 tool_b 工具的执行函数，用于设置用户年龄。
//
// 功能说明：
// 1. 将用户年龄存储在会话值中（key 为 "user-age"）
// 2. 从会话值中读取之前 tool_a 存储的用户姓名
// 3. 返回包含用户名和年龄的组合信息
//
// 参数：
//   - ctx: 上下文，其中包含会话信息
//   - in: 工具输入，包含用户提供的年龄
//
// 返回值：
//   - string: 包含用户名和年龄的格式化字符串
//   - error: 错误信息（本示例始终返回 nil）
func toolBFn(ctx context.Context, in *ToolBInput) (string, error) {
	// 将用户年龄存储到会话值中
	adk.AddSessionValue(ctx, "user-age", in.Age)

	// 从会话值中读取 tool_a 之前存储的用户姓名
	// 演示了会话值在同一会话不同工具间的数据共享功能
	userName, _ := adk.GetSessionValue(ctx, "user-name")

	// 返回组合的用户信息
	return fmt.Sprintf("user-name: %v, user-age: %v", userName, in.Age), nil
}
