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
// 本文件实现 Ralph Loop（自主代理循环）的核心驱动逻辑，
// 定义了循环的配置结构、结果结构以及"每轮重新注入同一提示词"的执行引擎。
//
// 核心思路：
//  1. RalphLoopConfig：描述一轮循环如何配置（代理、提示词、最大轮数、完成承诺、完成验证器、事件回调）。
//  2. runOneTurn：为单独一轮创建一个新的 TypedRunner，把固定提示词作为用户消息投喂给代理，
//     逐个消费事件并拼接模型输出的文本作为该轮结果。
//  3. Run：外层循环逐轮驱动。每轮结束后检查输出是否包含完成承诺：
//     - 若包含且 VerifyCompletion 校验通过，则标记完成并返回；
//     - 若包含但校验拒绝，则继续下一轮；
//     - 若达到 MaxTurns 仍未完成，则正常终止。
//     每轮开始前还会检查 ctx 是否被取消，以支持优雅停止。
package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// RalphLoopConfig configures a Ralph Loop — an autonomous agent loop where the
// same prompt is fed to an agent repeatedly. Each turn, the agent gets a fresh
// context window but discovers prior work via persistent tools (e.g. filesystem).
//
// The loop exits when:
//  1. The agent outputs the CompletionPromise AND VerifyCompletion accepts, or
//  2. MaxTurns is reached.
//
// 配置说明（中文补充）：
// 每轮之间代理不持有历史上下文，而是通过持久化工具（如文件系统）自行发现上一轮的成果，
// 从而实现"短上下文 + 外部状态"的自主迭代。
type RalphLoopConfig struct {
	// Agent is the agent to run each turn. The same agent instance is reused
	// across turns; each turn gets a fresh prompt so the agent sees a clean
	// context window.
	// 每一轮都要运行的代理实例。跨轮复用一个代理实例，每轮投喂全新提示词以获得干净的上下文窗口。
	Agent adk.Agent

	// Prompt is the task description re-injected every turn.
	// 每轮都重新注入的任务描述提示词。
	Prompt string

	// MaxTurns is the maximum number of turns before forced stop. Required.
	// 达到该轮数上限后强制停止（必填）。
	MaxTurns int

	// CompletionPromise is the string the agent must output to signal completion.
	// Defaults to "<COMPLETE/>" if empty.
	// 代理需要输出的完成信号字符串，为空时默认 "<COMPLETE/>"。
	CompletionPromise string

	// VerifyCompletion is called when the agent outputs the CompletionPromise.
	// Return nil to accept completion, or a non-nil error to reject and continue.
	// The error message is logged for observability.
	// Optional. If nil, the completion promise is always accepted.
	// 当代理输出完成承诺时被调用：返回 nil 表示接受完成；返回非 nil 错误表示拒绝并继续。
	// 错误消息会被打印以便观察。可省略，省略时完成承诺一律被接受。
	VerifyCompletion func(ctx context.Context) error

	// OnEvent is called for each agent event during a turn, for observability.
	// Optional.
	// 每轮中每个代理事件都会触发该回调，用于观察/记录。可省略。
	OnEvent func(event *adk.AgentEvent)
}

// RalphLoopResult contains the outcome of a Ralph Loop execution.
//
// 结果字段说明（中文补充）：
// 记录循环最终是否完成、共执行轮数、最大轮数、停止原因及错误信息。
type RalphLoopResult struct {
	// Complete is true if the agent output the CompletionPromise and
	// VerifyCompletion accepted.
	// 代理输出完成承诺且 VerifyCompletion 校验通过时为 true。
	Complete bool

	// Turns is the number of turns executed.
	// 已执行的轮数。
	Turns int

	// MaxTurns is the configured maximum.
	// 配置的最大轮数。
	MaxTurns int

	// StopCause is the reason the loop stopped.
	// 循环停止的原因描述（completed promise accepted / max turns reached / context cancelled 等）。
	StopCause string

	// Err is non-nil if the loop exited due to an error.
	// 循环因错误退出时非 nil。
	Err error
}

// RalphLoop is an autonomous agent loop that re-injects the same prompt each
// turn. Create with NewRalphLoop, then call Run to execute.
//
// 使用方式：通过 NewRalphLoop 创建实例，再调用 Run 同步执行循环。
type RalphLoop struct {
	config RalphLoopConfig // 循环配置
}

// NewRalphLoop creates a new Ralph Loop with the given configuration.
func NewRalphLoop(config RalphLoopConfig) *RalphLoop {
	if config.CompletionPromise == "" {
		config.CompletionPromise = "<COMPLETE/>" // 缺省完成承诺字符串
	}
	return &RalphLoop{config: config}
}

// runOneTurn executes a single agent turn via Runner and returns the
// concatenated text output from the agent.
//
// 执行逻辑：
// 1. 为当前轮新建一个 TypedRunner（每轮使用独立 Runner）。
// 2. 将固定提示词包装成用户消息，通过 Runner.Run 投喂给代理。
// 3. 遍历事件迭代器，汇总事件中的错误与模型文本输出。
// 4. 若事件回调已配置则逐个回调；拼接所有模型输出内容后返回。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - output: 该轮代理拼接后的纯文本输出
//   - err: 该轮执行中出现的错误
func (rl *RalphLoop) runOneTurn(ctx context.Context) (output string, err error) {
	cfg := rl.config

	// 创建类型化 Runner，每一轮都是全新的执行环境
	runner := adk.NewTypedRunner(adk.RunnerConfig{
		Agent: cfg.Agent,
	})

	// 把固定提示词作为用户消息运行
	iter := runner.Run(ctx, []*schema.Message{schema.UserMessage(cfg.Prompt)})

	// 收集该轮的全部输出文本与事件回显
	var response strings.Builder
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			return "", event.Err
		}

		// 事件回调，便于外部观察每轮过程
		if cfg.OnEvent != nil {
			cfg.OnEvent(event)
		}

		// 累加模型输出的文本内容
		if event.Output != nil && event.Output.MessageOutput != nil {
			if m := event.Output.MessageOutput.Message; m != nil && m.Content != "" {
				response.WriteString(m.Content)
			}
		}
	}

	return response.String(), nil
}

// Run executes the Ralph Loop synchronously, returning when the loop completes.
// The outer loop drives turn iteration and validates completion externally.
//
// 执行逻辑：
// 1. 循环直到达到 MaxTurns。
// 2. 每轮前检查 ctx 是否已取消，取消则返回 context cancelled 结果。
// 3. 调用 runOneTurn 执行一轮；出错则直接返回错误结果。
// 4. 若本轮输出包含完成承诺，则调用 VerifyCompletion 校验：
//   - 校验通过：返回完成结果；
//   - 校验不通过：打印拒绝信息并继续下一轮。
//
// 5. 未包含完成承诺则打印提示继续下一轮。
// 6. 达到最大轮数仍未完成时，返回 max turns reached 结果。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - *RalphLoopResult: 循环结果（完整、轮数、停止原因、错误等）
func (rl *RalphLoop) Run(ctx context.Context) *RalphLoopResult {
	cfg := rl.config

	for turn := 1; turn <= cfg.MaxTurns; turn++ {
		// 支持外部取消循环
		if ctx.Err() != nil {
			return &RalphLoopResult{Turns: turn - 1, MaxTurns: cfg.MaxTurns, StopCause: "context cancelled", Err: ctx.Err()}
		}

		fmt.Printf("\n=== Turn %d/%d ===\n", turn, cfg.MaxTurns)

		// 执行当前轮
		output, err := rl.runOneTurn(ctx)
		if err != nil {
			return &RalphLoopResult{Turns: turn, MaxTurns: cfg.MaxTurns, Err: err}
		}

		// 在外部校验完成条件：输出中是否包含完成承诺
		if strings.Contains(output, cfg.CompletionPromise) {
			if cfg.VerifyCompletion != nil {
				if verifyErr := cfg.VerifyCompletion(ctx); verifyErr != nil {
					fmt.Printf("\n✗ Completion rejected: %v. Continuing.\n", verifyErr)
					continue // 校验未通过，继续下一轮
				}
			}
			fmt.Printf("\n✓ Completion accepted!\n")
			return &RalphLoopResult{Complete: true, Turns: turn, MaxTurns: cfg.MaxTurns, StopCause: "completion promise accepted"}
		}

		// 本轮输出中未发现完成承诺，继续
		fmt.Printf("\n⟳ No completion promise. Continuing.\n")
	}

	// 达到最大轮数仍未完成
	return &RalphLoopResult{Turns: cfg.MaxTurns, MaxTurns: cfg.MaxTurns, StopCause: "max turns reached"}
}
