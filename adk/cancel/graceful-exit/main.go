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

// Package main demonstrates graceful agent cancellation on OS interrupt (Ctrl-C)
// and subsequent resumption from a saved checkpoint.
//
// # What This Example Shows
//
// The ADK Cancel mechanism (adk.WithCancel) lets you shut down a running agent
// cleanly, without losing progress. When a CheckPointStore is configured, the
// cancel automatically persists a checkpoint. A new Runner can later resume from
// that checkpoint, continuing exactly where the agent was interrupted.
//
// The agent is configured with tools AND a nested AgentTool so it makes
// multiple ChatModel → ToolCall rounds across agent layers. This is essential:
// CancelAfterChatModel fires BETWEEN rounds (after a ChatModel call finishes),
// and WithRecursive propagates the cancel to the nested agent inside the
// AgentTool, so whichever layer's ChatModel finishes first triggers the cancel.
// This speeds up the graceful exit because the inner agent can reach its own
// safe-point independently of the outer agent.
//
// This example runs in two phases:
//
//  1. Run + Cancel — A root agent starts a multi-step research task, delegating
//     analysis to a nested sub-agent via AgentTool. When the user presses
//     Ctrl-C (SIGINT/SIGTERM), the cancel function fires with CancelAfterChatModel
//     mode, WithRecursive, and a 30-second timeout. WithRecursive propagates the
//     cancel into the nested agent — whichever layer's ChatModel finishes first
//     triggers the safe-point, speeding up the graceful exit. The checkpoint is
//     saved automatically. If no safe-point is reached within 30 seconds, the
//     cancel escalates to CancelImmediate.
//
//  2. Resume — A new Runner resumes from the saved checkpoint. The agent
//     continues from whatever layer was interrupted and completes the task.
//
// # Key ADK APIs Demonstrated
//
//   - adk.WithCancel() — creates a cancel option + cancel function pair
//   - adk.WithCheckPointID(id) — associates a checkpoint ID with the run
//   - adk.WithAgentCancelMode(adk.CancelAfterChatModel) — waits for ChatModel safe-point
//   - adk.WithRecursive() — propagates cancel to nested AgentTools for faster safe-point
//   - adk.WithAgentCancelTimeout(d) — escalates to CancelImmediate after timeout
//   - adk.CancelError — the error surfaced via AgentEvent.Err on cancellation
//   - adk.NewAgentTool — wraps an Agent as a tool for nested agent topology
//   - Runner.Resume(ctx, checkpointID) — resumes from saved checkpoint
//
// # How to Run
//
// Set the model environment variables (see adk/common/model for details).
//
// Option A — OpenAI:
//
//	export OPENAI_API_KEY=sk-...
//	export OPENAI_MODEL=gpt-4o
//	export OPENAI_BASE_URL=https://api.openai.com/v1
//
// Option B — Ark (Volcengine):
//
//	export MODEL_TYPE=ark
//	export ARK_API_KEY=...
//	export ARK_MODEL=...
//	export ARK_BASE_URL=...
//
// Then run:
//
//	go run ./adk/cancel/graceful-exit/
//
// Press Ctrl-C while the agent is working to trigger the cancel. WithRecursive
// ensures the cancel reaches whichever agent layer is active. The program will
// print the cancel info, then automatically resume and complete the task.

// 文件功能说明（中文补充）：
// 本示例演示 ADK 的"取消（Cancel）机制"与"从检查点恢复"：
//  1. 使用 adk.WithCancel() 得到 cancelOpt（挂到 Runner.Run 上启用取消）与 cancelFn（触发取消）。
//  2. 捕捉系统中断信号（Ctrl-C / SIGINT / SIGTERM），收到信号后以 CancelAfterChatModel 模式、
//     WithRecursive 递归传播、30 秒超时升级这三种配置发起优雅取消：
//     - CancelAfterChatModel：等待当前 ChatModel 调用结束（安全点）后再取消；
//     - WithRecursive：把取消递归传播到嵌套在 AgentTool 里的子代理，任何一层先到达安全点即触发取消；
//     - WithAgentCancelTimeout：30 秒内未到安全点则升级为 CancelImmediate 强制中断。
//     取消时若配置了 CheckPointStore，会自动保存检查点。
//  3. 第一阶段运行结束后，用同一个 CheckPointStore 新建 Runner，通过 Runner.Resume 从检查点
//     恢复执行，代理从上一次被中断的那一层（根代理或子代理）继续完成任务。
//
// 代理拓扑（两层嵌套）：
//
//	researcher（根代理，ChatModel → search_web / analyst_tool）
//	  └── analyst（子代理，ChatModel → analyze_data / summarize_findings）
//
// 根代理把分析任务通过 AgentTool 委托给子代理，形成多轮"模型-工具"调用，
// 使 WithRecursive 有窗口把 CancelAfterChatModel 向嵌套层传播，加速优雅退出。
//
// 控制台输出使用 ANSI 颜色区分系统消息（黄/绿/红/暗色）与模型输出（青色）。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/eino/adk"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	commonmodel "github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/store"
)

// ANSI escape codes for colored terminal output.
// System messages (cancel info, phase headers) use these to stand out from model output.
// ANSI 转义码：用于在终端输出中给系统消息上色，与模型输出区分开。
const (
	colorReset  = "\033[0m"
	colorYellow = "\033[33m" // cancel/signal messages —— 黄色：取消/信号消息
	colorGreen  = "\033[32m" // phase headers / success —— 绿色：阶段标题/成功
	colorRed    = "\033[31m" // errors / escalation —— 红色：错误/升级强制取消
	colorCyan   = "\033[36m" // model output —— 青色：模型输出
	colorDim    = "\033[2m"  // dimmed separator lines —— 暗色：分隔线
)

// sysMsg 以指定颜色打印一条系统消息（消息前后自动加换行与颜色复位）。
func sysMsg(color, msg string) {
	fmt.Printf("\n%s%s%s\n", color, msg, colorReset)
}

// sysMsgf 以指定颜色并按格式串打印一条系统消息。
func sysMsgf(color, format string, args ...any) {
	fmt.Printf("\n%s"+format+"%s\n", append([]any{color}, append(args, colorReset)...)...)
}

// checkpointID 是本示例使用的检查点 ID，取消保存与恢复共用该 ID。
const checkpointID = "graceful-exit-demo"

// --- Mock tools for the nested agent topology ---
// The root agent uses search_web, then delegates to the analyst AgentTool.
// The analyst sub-agent uses analyze_data and summarize_findings.
// This creates multiple ChatModel calls across two agent layers, giving
// WithRecursive a window to propagate CancelAfterChatModel inward.
// 两层嵌套代理拓扑用的模拟工具：根代理用 search_web，子代理用 analyze_data 和 summarize_findings，
// 跨两个代理层形成多次 ChatModel 调用，为 WithRecursive 向内传播取消创造条件。

// searchInput 定义 search_web 工具的输入参数结构。
type searchInput struct {
	Query string `json:"query" jsonschema:"description=The search query"` // 搜索关键词
}

// analyzeInput 定义 analyze_data 工具的输入参数结构。
type analyzeInput struct {
	Content string `json:"content" jsonschema:"description=The content to analyze"` // 待分析内容
	Aspect  string `json:"aspect" jsonschema:"description=The aspect to focus on"`  // 重点分析的角度
}

// summarizeInput 定义 summarize_findings 工具的输入参数结构。
type summarizeInput struct {
	Findings []string `json:"findings" jsonschema:"description=List of findings to summarize"` // 待汇总的发现列表
}

// searchWeb 模拟一次较慢的网络搜索（每次 500ms），给用户留出按 Ctrl-C 的时间。
func searchWeb(_ context.Context, input *searchInput) (string, error) {
	// Simulate a slow network call — gives the user time to press Ctrl-C.
	time.Sleep(500 * time.Millisecond)
	return fmt.Sprintf("[Search results for %q]: "+
		"1. Ancient radio signals detected from Proxima Centauri system. "+
		"2. New study suggests periodic patterns in deep-space signals. "+
		"3. SETI confirms non-natural origin hypothesis for Signal X-47.", input.Query), nil
}

// analyzeData 模拟数据分析（每次 500ms），返回带周期性规律的分析结论。
func analyzeData(_ context.Context, input *analyzeInput) (string, error) {
	time.Sleep(500 * time.Millisecond)
	return fmt.Sprintf("[Analysis of %q focusing on %q]: "+
		"The pattern exhibits a 73-second periodicity with mathematical structure "+
		"consistent with an artificial origin. Confidence level: 94%%.", input.Content, input.Aspect), nil
}

// summarizeFindings 模拟汇总（每次 300ms），返回汇总结论与建议动作。
func summarizeFindings(_ context.Context, input *summarizeInput) (string, error) {
	time.Sleep(300 * time.Millisecond)
	return fmt.Sprintf("[Summary of %d findings]: "+
		"Multiple independent analyses confirm the signal's artificial nature. "+
		"Recommended action: escalate to priority observation queue.", len(input.Findings)), nil
}

func main() {
	// 创建背景上下文、共享的大模型与内存检查点存储
	ctx := context.Background()

	chatModel := commonmodel.NewChatModel()
	cpStore := store.NewInMemoryStore()

	// 用 utils.InferTool 创建工具，这些工具让代理产生多轮"模型-工具"行为。
	searchTool, err := utils.InferTool("search_web",
		"Search the web for information on a given query. Returns relevant articles.", searchWeb)
	if err != nil {
		log.Fatalf("create search tool: %v", err)
	}
	analyzeTool, err := utils.InferTool("analyze_data",
		"Analyze a piece of content focusing on a specific aspect.", analyzeData)
	if err != nil {
		log.Fatalf("create analyze tool: %v", err)
	}
	summarizeTool, err := utils.InferTool("summarize_findings",
		"Summarize a list of findings into a concise report.", summarizeFindings)
	if err != nil {
		log.Fatalf("create summarize tool: %v", err)
	}

	// --- 子代理 "analyst" ---
	// 拥有 analyze + summarize 工具，会被包装成 AgentTool 供外层代理调用，
	// 从而形成嵌套代理拓扑，使 WithRecursive 能把取消向内传播。
	analyst, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "analyst",
		Description: "Analyzes search results and produces a summary report",
		Instruction: "You are a data analyst. When given search results:\n" +
			"1. Use analyze_data to analyze the content.\n" +
			"2. Use summarize_findings to produce a final summary.\n" +
			"Always use BOTH tools before giving your answer.",
		Model: chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []einotool.BaseTool{analyzeTool, summarizeTool},
			},
		},
	})
	if err != nil {
		log.Fatalf("create analyst agent: %v", err)
	}

	// 把子代理包装成 AgentTool，外层代理可以像调用工具一样调用它。
	analystTool := adk.NewAgentTool(ctx, analyst)

	// --- 根代理 "researcher" ---
	// 直接使用 search_web，并把分析任务委托给 analyst AgentTool。
	// 期望的拓扑：
	//   researcher (ChatModel → search_web / analyst_tool)
	//     └── analyst (ChatModel → analyze_data / summarize_findings)
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "researcher",
		Description: "A research assistant that searches and delegates analysis",
		Instruction: "You are a research assistant. When given a research topic, " +
			"you MUST follow this workflow:\n" +
			"1. Use search_web to find information.\n" +
			"2. Use the analyst tool to analyze and summarize the results.\n" +
			"3. Present the final summary to the user with your commentary.\n" +
			"Always use search_web first, then delegate to the analyst.",
		Model: chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []einotool.BaseTool{searchTool, analystTool},
			},
			// EmitInternalEvents 会把嵌套 analyst 代理的事件上抛到顶层迭代器，便于实时观察。
			EmitInternalEvents: true,
		},
	})
	if err != nil {
		log.Fatalf("create agent: %v", err)
	}

	input := []adk.Message{
		schema.UserMessage("Research the topic: mysterious deep-space radio signals and their potential artificial origins."),
	}

	// =====================================================================
	// Phase 1: 运行带取消支持的代理
	// =====================================================================
	sysMsg(colorGreen, "╔══════════════════════════════════════════════════════════════╗")
	sysMsg(colorGreen, "║  Phase 1: Running agent (press Ctrl-C to cancel)            ║")
	sysMsg(colorGreen, "╚══════════════════════════════════════════════════════════════╝")
	fmt.Println()

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
		CheckPointStore: cpStore,
	})

	// WithCancel 返回两个值：
	//   cancelOpt —— 传给 Runner.Run 以启用本次执行的取消能力
	//   cancelFn —— 调用它来发起取消请求
	cancelOpt, cancelFn := adk.WithCancel()

	// WithCheckPointID 为本次运行绑定检查点 ID，取消时会自动持久化状态。
	iter := runner.Run(ctx, input, cancelOpt, adk.WithCheckPointID(checkpointID))

	// 在独立协程监听系统中断信号；收到 Ctrl-C 时发起优雅取消。
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		sysMsgf(colorYellow, "⚡ Received signal: %v — requesting cancel...", sig)

		// CancelAfterChatModel：等待当前 ChatModel 调用结束（安全点）再取消；
		// WithRecursive：把取消递归传播到嵌套的 analyst AgentTool —— 任何一层先到达安全点即触发取消，
		//   从而加快优雅退出；
		// WithAgentCancelTimeout：30 秒内未到达安全点则升级为 CancelImmediate 兜底强制取消。
		handle, contributed := cancelFn(
			adk.WithAgentCancelMode(adk.CancelAfterChatModel),
			adk.WithRecursive(),
			adk.WithAgentCancelTimeout(30*time.Second),
		)
		sysMsgf(colorYellow, "⚡ Cancel contributed: %v", contributed)

		// Wait 阻塞直到取消到达终态（安全取消或升级为立即取消）。
		if waitErr := handle.Wait(); waitErr != nil {
			sysMsgf(colorRed, "⚡ Cancel wait result: %v", waitErr)
		} else {
			sysMsg(colorGreen, "⚡ Cancel completed successfully — checkpoint saved")
		}
	}()

	// 消费事件流（并在其中检测 CancelError）。
	canceled := drainEvents(iter)

	// 停止监听信号，第二阶段不应再受中断影响。
	signal.Stop(sigCh)

	if !canceled {
		sysMsg(colorGreen, "Agent completed without cancellation.")
		return
	}

	// =====================================================================
	// Phase 2: 从保存的检查点恢复
	// =====================================================================
	fmt.Println()
	sysMsg(colorGreen, "╔══════════════════════════════════════════════════════════════╗")
	sysMsg(colorGreen, "║  Phase 2: Resuming from checkpoint                          ║")
	sysMsg(colorGreen, "╚══════════════════════════════════════════════════════════════╝")
	fmt.Println()

	// 用同一个代理与同一个 CheckPointStore 新建 Runner。
	// 生产环境中 store 通常是持久化后端（Redis、DB 等），可以在另一个进程或重启后恢复。
	resumeRunner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
		CheckPointStore: cpStore,
	})

	// Resume 从取消时保存的检查点继续执行；
	// 代理会从上次被中断的那一层（根代理或嵌套子代理）接着往下走。
	resumeIter, err := resumeRunner.Resume(ctx, checkpointID)
	if err != nil {
		log.Fatalf("resume failed: %v", err)
	}

	drainEvents(resumeIter)

	fmt.Println()
	sysMsg(colorGreen, "✓ Done — agent resumed and completed successfully.")
}

// drainEvents 消费迭代器中的所有事件：打印流式/非流式输出与工具调用，
// 并检测 CancelError。返回 true 表示遇到了取消错误。
// 事件按 AgentName 加前缀，以区分顶层输出与嵌套输出。
//
// 参数：
//   - iter: 代理事件迭代器
//
// 返回值：
//   - bool: 是否检测到取消（CancelError）
func drainEvents(iter *adk.AsyncIterator[*adk.AgentEvent]) bool {
	for {
		event, ok := iter.Next()
		if !ok {
			return false
		}

		if event.Err != nil {
			var cancelErr *adk.CancelError
			if errors.As(event.Err, &cancelErr) {
				// 打印取消信息（模式与是否升级）
				sysMsg(colorDim, "────────────────────────────────────────────────────────────")
				sysMsg(colorYellow, "⚡ CancelError received:")
				sysMsgf(colorYellow, "    Mode:      %v", cancelErr.Info.Mode)
				sysMsgf(colorYellow, "    Escalated: %v", cancelErr.Info.Escalated)
				sysMsg(colorDim, "────────────────────────────────────────────────────────────")
				return true
			}
			log.Printf("unexpected error: %v", event.Err)
			return false
		}

		// 依据发出事件的代理名确定显示前缀
		prefix := fmt.Sprintf("[%s] ", event.AgentName)

		// 打印流式/非流式消息内容
		if event.Output != nil && event.Output.MessageOutput != nil {
			if s := event.Output.MessageOutput.MessageStream; s != nil {
				// 流式输出：逐块接收并打印
				first := true
				for {
					chunk, recvErr := s.Recv()
					if recvErr != nil {
						if recvErr == io.EOF {
							break
						}
						// 当 CancelImmediate 触发时出现 StreamCanceledError 属正常现象。
						break
					}
					if first {
						// 首次出现时打印前缀与青色开始
						fmt.Print(colorDim + prefix + colorReset + colorCyan)
						first = false
					}
					fmt.Print(chunk.Content)
				}
				if !first {
					fmt.Print(colorReset + "\n")
				}
			} else if m := event.Output.MessageOutput.Message; m != nil {
				if m.Content != "" {
					fmt.Printf("%s%s%s%s%s%s\n", colorDim, prefix, colorReset, colorCyan, m.Content, colorReset)
				}
				// 展示工具调用（模型发起的调用）
				for _, tc := range m.ToolCalls {
					sysMsgf(colorDim, "%s  → tool call: %s(%s)", prefix, tc.Function.Name, tc.Function.Arguments)
				}
				// 展示工具结果
				if m.Role == schema.Tool {
					sysMsgf(colorDim, "%s  ← tool result: %.100s...", prefix, m.Content)
				}
			}
		}
	}
}
