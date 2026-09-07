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

// Package main demonstrates the "Ralph Loop" pattern using the TurnLoop API.
//
// The Ralph Loop (originated by Geoffrey Huntley) is an autonomous agent loop
// where the SAME prompt is fed to an AI agent repeatedly. Each turn, the agent
// gets a fresh context window but discovers prior work via the filesystem (files
// persist across turns via InMemoryBackend).
//
// The loop exits only when:
//  1. The agent outputs a completion promise (<COMPLETE/>) AND a verification
//     gate confirms all BUG: markers in the project have been resolved.
//  2. Or max turns are reached.
//
// This example pre-seeds a buggy URL shortener project with ~15 intentional
// bugs marked with BUG: comments. The agent must iteratively find, fix, and
// remove these markers across multiple turns.
//
// Key TurnLoop features demonstrated:
//   - RalphLoop wrapping TurnLoop to drive the push-based event loop
//   - InMemoryBackend + filesystem middleware for persistent file tools
//   - VerifyCompletion as the verification gate
//   - WrapInvokableToolCall handler to make tool errors non-fatal (returns error as string)
//   - ModelRetryConfig for resilient API calls with exponential backoff

// 文件功能说明（补充）：
// 本文件是 Ralph Loop 示例的入口，演示如何驱动一个"自主 AI 开发代理"循环：
//  1. 通过 InMemoryBackend 在内存中预置一个带 ~15 处故意缺陷（以 BUG: 注释标记）的
//     URL 短链接 Go 工程（store.go / handler.go / handler_test.go / main.go / README.md）。
//  2. 构建绑定文件系统工具（ls / read_file / write_file / edit_file / grep / glob）的代理，
//     并挂载两个中间件：
//     - filesystem 中间件：将文件系统工具暴露给模型；
//     - errorTolerantToolHandler：容错工具调用中间件，把工具返回的错误转换成字符串返回给模型，
//     使工具调用失败不会直接终止对话。
//  3. 用同一份 taskPrompt 反复投喂代理（每轮全新上下文窗口），代理通过文件系统发现上一轮成果。
//  4. 每轮使用 Runner 执行一次代理对话，收集文本输出；
//     当输出包含完成承诺 <COMPLETE/> 且校验器确认所有 BUG: 标记已被清除时才结束循环，
//     否则最多运行 MaxTurns 轮。
//  5. 循环结束后打印运行摘要与内存文件系统最终状态。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/filesystem: 内存文件系统后端
// - github.com/cloudwego/eino/adk/middlewares/filesystem: 文件系统工具中间件
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/filesystem"
	fsmiddleware "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	commonmodel "github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
)

const completionPromise = "<COMPLETE/>"

// taskPrompt 是每一轮都会重新注入给代理的固定任务提示词。
// 它描述了：
//   - 目标项目：/project 目录下含多个缺陷的 Go HTTP URL 短链接服务
//   - 交付物：store.go、handler.go、handler_test.go、main.go、README.md 全部正确
//   - 已知问题清单（可能需要修复的缺陷列表）
//   - 约束：只用标准库、用 edit_file 精准修复、每轮最多修 2~3 个问题、
//     修复后删除对应的 BUG: 注释、每次编辑后重新读取文件校验
//   - 工作流：检查 BUG: 注释 -> 修复 -> 删除标记 -> 复读校验 -> 全部完成后输出 <COMPLETE/>
//
// 提示词要求代理在输出完成承诺前必须用 grep 确认项目里已无 BUG: 标记。
const taskPrompt = `You are an autonomous AI developer working in a loop. Each iteration you receive this same prompt.
You have filesystem tools (ls, read_file, write_file, edit_file, grep, glob) to read and write files.

YOUR TASK:
The /project/ directory contains a Go HTTP URL shortener service with MULTIPLE bugs and missing features.
Your job is to review, fix, and complete the code until it is production-ready.

DELIVERABLES (all must be present and correct):
1. /project/store.go       — URLStore with Shorten, Resolve, Stats methods
2. /project/handler.go     — HTTP handlers: POST /shorten, GET /:code (redirect), GET /stats/:code
3. /project/handler_test.go — At least 8 table-driven tests using httptest
4. /project/main.go        — Wire everything, listen on :8080
5. /project/README.md      — API docs with curl examples

KNOWN ISSUES TO FIX (some may already be fixed from prior iterations):
- store.go: Shorten() does not validate URLs (must require scheme + host)
- store.go: Shorten() does not check for duplicate URLs
- store.go: Stats() is not implemented (returns 0 always)
- handler.go: POST /shorten returns 200 instead of 201
- handler.go: GET /:code does not increment the hit counter
- handler.go: error responses are plain text, should be JSON {"error":"..."}
- handler_test.go: only has 3 test cases, needs at least 8
- handler_test.go: does not test error responses (400, 404, 409)
- main.go: missing graceful shutdown
- README.md: missing curl examples for error cases

CONSTRAINTS:
- Use ONLY the Go standard library.
- Do NOT rewrite files from scratch. Use edit_file for targeted fixes.
- Fix at most 2-3 issues per iteration. Do NOT try to fix everything at once.
- After fixing a bug, REMOVE the corresponding BUG: comment that described it.
- After each edit, re-read the file to verify your change is correct.

WORKFLOW:
1. Use ls and read_file to check what exists and find remaining BUG: comments.
2. Pick 2-3 BUG: comments to fix. Apply targeted edits with edit_file.
3. IMPORTANT: Remove the BUG: comment line(s) for each bug you fix.
4. Re-read the edited files to verify your changes are correct.
5. If ALL BUG: comments have been removed AND all 5 deliverables are complete, output EXACTLY: <COMPLETE/>
   Do NOT output <COMPLETE/> until you have grep'd for "BUG:" and confirmed zero results.
`

func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建大模型与内存文件系统后端
	chatModel := commonmodel.NewChatModel()
	backend := filesystem.NewInMemoryBackend()

	// 预置一个带缺陷的初始项目到内存文件系统。
	seedBuggyProject(ctx, backend)

	// 构建文件系统工具中间件（将 ls / read / write / edit / grep / glob 等工具注入代理）。
	fsMw, err := fsmiddleware.New(ctx, &fsmiddleware.MiddlewareConfig{
		Backend: backend, // 使用内存后端，文件在轮次之间持久保存
	})
	if err != nil {
		log.Fatalf("create filesystem middleware: %v", err)
	}

	// 构建代理：挂载文件系统中间件与容错工具调用中间件，
	// 并配置模型重试（最多重试 3 次，指数退避 5s/10s/20s）以增强 API 调用的鲁棒性。
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "ralph",
		Instruction: "You are an autonomous AI developer. " +
			"Use the filesystem tools to read and write code files. " +
			"Follow the task instructions precisely. " +
			"When all deliverables are complete, output exactly: " + completionPromise,
		Model:    chatModel,
		Handlers: []adk.ChatModelAgentMiddleware{fsMw, &errorTolerantToolHandler{}},
		ModelRetryConfig: &adk.ModelRetryConfig{
			MaxRetries: 3,
			BackoffFunc: func(_ context.Context, attempt int) time.Duration {
				return time.Duration(5<<(attempt-1)) * time.Second
			},
		},
	})
	if err != nil {
		log.Fatalf("create agent: %v", err)
	}

	// 创建 Ralph Loop 并配置循环参数：
	// - 同一份提示词每轮重新注入
	// - 最多 10 轮
	// - 完成验证器：在文件系统中 grep "BUG:"，若仍有残留则拒绝完成并继续
	// - 事件回调：打印每个代理事件
	rl := NewRalphLoop(RalphLoopConfig{
		Agent:             agent,
		Prompt:            taskPrompt,
		MaxTurns:          10,
		CompletionPromise: completionPromise,
		VerifyCompletion: func(ctx context.Context) error {
			bugs, _ := backend.GrepRaw(ctx, &filesystem.GrepRequest{
				Path:    "/project",
				Pattern: "BUG:",
			})
			if len(bugs) > 0 {
				msg := fmt.Sprintf("%d BUG markers remaining", len(bugs))
				for _, b := range bugs {
					msg += fmt.Sprintf("\n    %s:%d: %s", b.Path, b.Line, strings.TrimSpace(b.Content))
				}
				return fmt.Errorf("%s", msg)
			}
			return nil
		},
		OnEvent: func(event *adk.AgentEvent) {
			prints.Event(event)
		},
	})

	// 同步运行 Ralph Loop。
	result := rl.Run(ctx)

	// --- 运行摘要 ---
	fmt.Println()
	fmt.Println("=== Ralph Loop Complete ===")
	fmt.Printf("Stop cause:  %s\n", result.StopCause)
	fmt.Printf("Turns:       %d/%d\n", result.Turns, result.MaxTurns)
	fmt.Printf("Complete:    %v\n", result.Complete)
	if result.Err != nil {
		fmt.Printf("Exit error:  %v\n", result.Err)
	}

	// 打印内存文件系统的最终状态（目录结构与各文件行数）。
	fmt.Println()
	fmt.Println("=== Final Filesystem State ===")
	const projectDir = "/project"
	files, err := backend.LsInfo(ctx, &filesystem.LsInfoRequest{Path: projectDir})
	if err != nil {
		log.Printf("ls %s: %v", projectDir, err)
		return
	}
	for _, f := range files {
		fullPath := projectDir + "/" + f.Path
		fmt.Printf("  %s", f.Path)
		if f.IsDir {
			fmt.Println("/")
			continue
		}
		content, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: fullPath})
		if err != nil {
			fmt.Printf("  (read error: %v)\n", err)
			continue
		}
		lines := strings.Count(content.Content, "\n") + 1
		fmt.Printf("  (%d lines)\n", lines)
	}
}

// errorTolerantToolHandler 是一个 ChatModelAgent 中间件，
// 用于将工具调用的错误从"致命错误"转为"可返回给模型的文本"，从而使对话可以继续。
// 该类型内嵌 *adk.BaseChatModelAgentMiddleware，以复用默认的中间件方法实现。
type errorTolerantToolHandler struct {
	*adk.BaseChatModelAgentMiddleware
}

// WrapInvokableToolCall 包装经典 invokable 工具调用端点。
// 当底层工具调用返回错误时，不向上抛出错误，而是把错误信息格式化成字符串返回，
// 这样模型可以读到错误并尝试自我修正。
func (h *errorTolerantToolHandler) WrapInvokableToolCall(_ context.Context, endpoint adk.InvokableToolCallEndpoint, _ *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	return func(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
		result, err := endpoint(ctx, argumentsInJSON, opts...)
		if err != nil {
			return fmt.Sprintf("Error: %v", err), nil
		}
		return result, nil
	}, nil
}

// WrapEnhancedInvokableToolCall 包装增强版（结构化 ToolArgument/ToolResult）工具调用端点。
// 与 WrapInvokableToolCall 类似，把工具错误转换成文本形式的 ToolResult 返回给模型。
func (h *errorTolerantToolHandler) WrapEnhancedInvokableToolCall(_ context.Context, endpoint adk.EnhancedInvokableToolCallEndpoint, _ *adk.ToolContext) (adk.EnhancedInvokableToolCallEndpoint, error) {
	return func(ctx context.Context, toolArgument *schema.ToolArgument, opts ...tool.Option) (*schema.ToolResult, error) {
		result, err := endpoint(ctx, toolArgument, opts...)
		if err != nil {
			return &schema.ToolResult{
				Parts: []schema.ToolOutputPart{
					{
						Type: schema.ToolPartTypeText,
						Text: fmt.Sprintf("Error: %v", err),
					},
				},
			}, nil
		}
		return result, nil
	}, nil
}
