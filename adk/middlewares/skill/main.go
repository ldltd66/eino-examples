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
// 本文件是 "skill" 中间件示例：演示如何让代理掌握"技能（Skill）"——
// 技能是一类可被模型按名字加载并执行的提示词模板（存放在文件系统的 skills 目录），
// 代理在对话中根据需求动态装载对应技能，从而复用预定义的专家指令。
//
// 组装链：
// 1. 定位工作目录 adk/middlewares/skill/workdir，技能目录为其中 skills 子目录；
// 2. ark 创建大模型；local 创建本地文件系统后端；
// 3. filesystem 中间件：把文件系统工具（读/写/改文件）注入代理（StreamingShell 支持流式 shell）；
// 4. skill.NewBackendFromFilesystem：把"技能文件"映射为技能后端（从 skills 目录读取技能定义）；
// 5. skill.NewMiddleware：创建技能中间件（模型可调用 load_skill 等加载技能）；
// 6. 把 filesystem 中间件与 skill 中间件一起挂到代理 Handlers。
//
// 运行：让代理分析 workdir/test.log 文件，代理会先读取文件再用技能进行分析。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/adk/backend/local: 本地文件系统后端
// - github.com/cloudwego/eino-ext/components/model/ark: 火山引擎 ARK 模型
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/middlewares/filesystem: 文件系统工具中间件
// - github.com/cloudwego/eino/adk/middlewares/skill: 技能中间件
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cloudwego/eino-ext/adk/backend/local"
	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/skill"

	"github.com/cloudwego/eino-examples/adk/common/prints"
)

func main() {
	// 创建背景上下文，并定位工作目录与技能目录
	ctx := context.Background()
	pwd, _ := os.Getwd()
	workDir := filepath.Join(pwd, "adk", "middlewares", "skill", "workdir")
	skillsDir := filepath.Join(workDir, "skills")

	// 创建 ARK 大模型（需要 ARK_API_KEY 与 ARK_MODEL 环境变量）
	cm, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey: os.Getenv("ARK_API_KEY"),
		Model:  os.Getenv("ARK_MODEL"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// 创建本地文件系统后端
	be, err := local.NewBackend(ctx, &local.Config{})
	if err != nil {
		log.Fatal(err)
	}

	// 创建文件系统中间件：把读/写/改文件等工具注入代理，StreamingShell 提供流式命令执行
	fsm, err := filesystem.New(ctx, &filesystem.MiddlewareConfig{
		Backend:        be,
		StreamingShell: be,
	})
	if err != nil {
		log.Fatal(err)
	}

	// 从文件系统的 skills 目录创建技能后端（把技能文件加载为可调用的技能定义）
	skillBackend, err := skill.NewBackendFromFilesystem(ctx, &skill.BackendFromFilesystemConfig{
		Backend: be,
		BaseDir: skillsDir,
	})
	if err != nil {
		log.Fatalf("Failed to create skill backend: %v", err)
	}

	// 创建技能中间件：让代理能够按名字加载并执行技能
	sm, err := skill.NewMiddleware(ctx, &skill.Config{
		Backend: skillBackend,
	})
	if err != nil {
		log.Fatalf("Failed to create skill middleware: %v", err)
	}

	// 构建代理，挂载文件系统中间件与技能中间件
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "LogAnalysisAgent",
		Description: "An agent that can analyze logs",
		Instruction: "You are a helpful assistant.",
		Model:       cm,
		Handlers:    []adk.ChatModelAgentMiddleware{fsm, sm},
	})
	if err != nil {
		log.Fatalf("Failed to create agent: %v", err)
	}

	// 创建 Runner
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent: agent,
	})

	// 请求代理分析 workdir/test.log 文件
	input := fmt.Sprintf("Analyze the %s file", filepath.Join(workDir, "test.log"))
	log.Println("User: ", input)

	// 运行并打印事件
	iterator := runner.Query(ctx, input)
	for {
		event, ok := iterator.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			log.Printf("Error: %v\n", event.Err)
			break
		}

		prints.Event(event)
	}
}
