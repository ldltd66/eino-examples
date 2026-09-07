/*
 * Copyright 2026 CloudWeGo Authors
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

// 本文件是 chatwitheino 示例的入口程序。
// 基于 ADK (Agent Development Kit) 构建了一个完整的聊天 Agent 服务。
// 支持多种消息类型（Message / AgenticMessage），可选集成 CozeLoop 链路追踪，
// 通过 HTTP 服务器提供会话管理、流式对话、人工审批中断/恢复等能力。
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	adkstore "github.com/cloudwego/eino-examples/adk/common/store"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/mem"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/server"
)

func main() {
	ctx := context.Background()

	// 配置 CozeLoop 链路追踪（可选）
	// COZELOOP_WORKSPACE_ID=你的工作空间 ID
	// COZELOOP_API_TOKEN=你的访问令牌
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			log.Fatalf("cozeloop.NewClient failed: %v", err)
		}
		defer func() {
			time.Sleep(5 * time.Second)
			client.Close(ctx)
		}()
		callbacks.AppendGlobalHandlers(clc.NewLoopHandler(client))
	}

	switch msgops.KindFromEnv() {
	case msgops.KindAgentic:
		runTyped[*schema.AgenticMessage](ctx)
	default:
		runTyped[*schema.Message](ctx)
	}
}

// runTyped 是泛型入口，根据消息类型 M 构建 Agent 并启动 HTTP 服务。
// M 为 *schema.Message 或 *schema.AgenticMessage，由 MESSAGE_KIND 环境变量决定。
func runTyped[M adk.MessageType](ctx context.Context) {
	agent, err := buildAgentTyped[M](ctx)
	if err != nil {
		log.Fatalf("failed to build agent: %v", err)
	}

	// 使用内存存储保存 Agent 执行过程中的检查点（用于中断/恢复）
	checkpointStore := adkstore.NewInMemoryStore()

	sessionDir := msgops.DefaultSessionDir(msgops.KindOf[M]())
	log.Printf("message kind: %s", msgops.KindOf[M]())
	log.Printf("session dir: %s", sessionDir)

	workspaceDir := os.Getenv("WORKSPACE_DIR")
	if workspaceDir == "" {
		workspaceDir = "./data/workspace"
	}

	store, err := mem.NewStore[M](sessionDir)
	if err != nil {
		log.Fatalf("failed to create session store: %v", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	projectRoot := os.Getenv("PROJECT_ROOT")
	if projectRoot == "" {
		// 默认取程序启动目录；可通过 PROJECT_ROOT=/path/to/repo 覆盖，
		// 让 Agent 获得整个代码库的访问权限。
		if cwd, err := os.Getwd(); err == nil {
			projectRoot = cwd
		}
	}
	if abs, err := filepath.Abs(projectRoot); err == nil {
		projectRoot = abs
	}
	log.Printf("project root: %s", projectRoot)

	// EXAMPLES_DIR 指向 eino-examples 仓库根目录。
	// 默认优先取 PROJECT_ROOT/examples（若存在），否则取 PROJECT_ROOT。
	examplesDir := os.Getenv("EXAMPLES_DIR")
	if examplesDir == "" {
		candidate := filepath.Join(projectRoot, "examples")
		if fi, err := os.Stat(candidate); err == nil && fi.IsDir() {
			examplesDir = candidate
		} else {
			examplesDir = projectRoot
		}
	}
	if abs, err := filepath.Abs(examplesDir); err == nil {
		examplesDir = abs
	}
	log.Printf("examples dir: %s", examplesDir)

	srv := server.New[M](server.Config[M]{
		Agent:           agent,
		CheckPointStore: checkpointStore,
		Store:           store,
		WorkspaceDir:    workspaceDir,
		ProjectRoot:     projectRoot,
		ExamplesDir:     examplesDir,
		Port:            port,
	})

	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	log.Printf("starting server on http://%s:%s", host, port)
	srv.Spin()
}
