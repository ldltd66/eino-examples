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
// 本文件是 eino ADK 的聊天模型示例，演示了如何使用 ChatModelAgent 进行多轮对话。
// 主要功能包括：
// 1. 创建一个图书推荐代理（BookRecommendAgent）
// 2. 运行代理并获取初始推荐
// 3. 支持用户通过标准输入提供新输入，继续对话
// 4. 演示了检查点（CheckPoint）功能，支持对话状态的保存和恢复
//
// 关键特性：
// - 流式响应处理
// - 检查点存储和恢复
// - 用户输入交互
// - 多轮对话支持
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具组件接口
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印工具
// - github.com/cloudwego/eino-examples/adk/common/store: 内存存储实现
// - github.com/cloudwego/eino-examples/adk/intro/chatmodel/subagents: 子代理定义

package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	"github.com/cloudwego/eino-examples/adk/intro/chatmodel/subagents"
)

// main 函数是程序的入口点，演示了如何使用 eino ADK 进行多轮对话。
//
// 功能说明：
// 1. 创建图书推荐代理（BookRecommendAgent）
// 2. 配置 Runner 并启用流式响应和检查点存储
// 3. 执行初始查询，获取代理的初始推荐
// 4. 等待用户输入，继续对话
// 5. 使用检查点恢复对话状态，继续交互
//
// 执行流程：
// a. 创建代理和 Runner
// b. 执行初始查询 "recommend a book to me"
// c. 处理并打印代理的响应事件
// d. 等待用户输入新内容
// e. 使用检查点 ID "1" 恢复对话，继续交互
// f. 再次处理并打印代理的响应
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建图书推荐代理
	// 该代理专门用于推荐图书，包含相关的工具和指令
	a := subagents.NewBookRecommendAgent()

	// 创建 Runner 并配置代理执行环境
	// EnableStreaming: 启用流式响应，可以实时获取代理输出
	// CheckPointStore: 使用内存存储检查点，支持对话状态保存
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,                     // 启用流式处理
		Agent:           a,                        // 设置要运行的代理
		CheckPointStore: store.NewInMemoryStore(), // 使用内存存储检查点
	})

	// 执行初始查询
	// 使用 CheckPointID("1") 创建检查点，以便后续恢复对话
	iter := runner.Query(ctx, "recommend a book to me", adk.WithCheckPointID("1"))

	// 处理初始查询的响应事件
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			// 如果发生错误，记录并退出程序
			log.Fatal(event.Err)
		}

		// 打印事件信息
		prints.Event(event)
	}

	// 等待用户输入新内容
	// 使用标准输入获取用户的新输入
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Print("\nyour input here: ") // 提示用户输入
	scanner.Scan()                   // 读取用户输入
	fmt.Println()                    // 换行
	nInput := scanner.Text()         // 获取输入的文本

	// 使用检查点恢复对话
	// 通过检查点 ID "1" 恢复之前的对话状态
	// WithToolOptions 传递新的用户输入给代理
	iter, err := runner.Resume(ctx, "1", adk.WithToolOptions([]tool.Option{subagents.WithNewInput(nInput)}))
	if err != nil {
		// 恢复失败时，记录错误并退出程序
		log.Fatal(err)
	}

	// 处理恢复后的响应事件
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}

		if event.Err != nil {
			// 如果发生错误，记录并退出程序
			log.Fatal(event.Err)
		}

		// 打印事件信息
		prints.Event(event)
	}
}
