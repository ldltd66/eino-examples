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
// 本示例演示"嵌套中断"（Nested Interrupt）机制，
// 即外层工具的审批中断与内层工作流的风险审查中断相互独立工作。
//
// 中断层级说明：
// 1. 外层中断（InvokableApprovableTool）：工具调用前的用户审批
// 2. 内层中断（工作流内的 StatefulInterrupt）：金额 >$1000 时的风险评估审批
//
// 转账工作流：
// a. 校验节点（validate）：验证转账金额合法性
// b. 风险审查与执行节点（risk_check_and_execute）：
//    - 金额 >$1000：触发内部风险团队审批中断
//    - 金额 <=$1000：直接执行转账
//    - 恢复后根据审批结果执行或拒绝
//
// 中断恢复流程：
// 每次中断后，程序读取中断 ID，等待用户输入 Y/N 决定
// 然后通过 Runner.ResumeWithParams 恢复执行。
// 总共有两层中断，用户需各审批一次。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具（Workflow 和中断）
// - github.com/cloudwego/eino/schema: 模式（类型注册）
// - github.com/cloudwego/eino-examples/adk/common/model: 通用模型创建
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/common/store: 检查点存储
// - github.com/cloudwego/eino-examples/adk/common/tool: 工具包装器
// - github.com/cloudwego/eino-examples/adk/common/tool/graphtool: 图工具封装

package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
	"github.com/cloudwego/eino-examples/adk/common/tool/graphtool"
)

// TransferInput 定义转账工具的输入参数结构。
type TransferInput struct {
	FromAccount string  `json:"from_account" jsonschema_description:"Source account ID"`    // 转出账户 ID
	ToAccount   string  `json:"to_account" jsonschema_description:"Destination account ID"` // 转入账户 ID
	Amount      float64 `json:"amount" jsonschema_description:"Amount to transfer"`         // 转账金额
}

// TransferOutput 定义转账工具的最终输出结构。
type TransferOutput struct {
	TransactionID string  `json:"transaction_id"` // 交易编号
	Status        string  `json:"status"`         // 交易状态
	Message       string  `json:"message"`        // 交易消息
	FromBalance   float64 `json:"from_balance"`   // 转出后余额
	ToBalance     float64 `json:"to_balance"`     // 转入后余额
}

// InternalApprovalInfo 定义内部风险审查的中断信息。
// 用于向风险团队展示转账审查的具体步骤和金额信息。
type InternalApprovalInfo struct {
	Step    string // 审查步骤名称
	Message string // 审查消息
}

// String 将内部审批信息格式化为展示文本。
func (ai *InternalApprovalInfo) String() string {
	return fmt.Sprintf("\n[INTERNAL WORKFLOW APPROVAL]\nStep: %s\nMessage: %s\nApprove? (Y/N):", ai.Step, ai.Message)
}

// InternalApprovalResult 定义内部风险审查的结果。
type InternalApprovalResult struct {
	Approved bool   // 是否批准
	Comment  string // 审查意见/评论
}

// init 在包初始化时注册需要序列化的类型。
func init() {
	schema.Register[*InternalApprovalInfo]()   // 注册内部审批信息
	schema.Register[*InternalApprovalResult]() // 注册内部审批结果
	schema.Register[*validationResult]()       // 注册校验结果
}

// validationResult 定义转账校验节点的输出。
type validationResult struct {
	Valid       bool    // 是否合法
	FromAccount string  // 转出账户
	ToAccount   string  // 转入账户
	Amount      float64 // 转账金额
}

// NewTransferToolWithInternalInterrupt 创建并返回带内部中断的转账工具（transfer_funds）。
//
// 功能说明：
// 使用 compose.Workflow 构建转账工作流：
// a. 校验节点：验证金额合法性（金额必须大于 0）
// b. 风险审查与执行节点：
//   - 金额 >$1000：触发内部风险团队审批中断（StatefulInterrupt）
//   - 金额 <=$1000：直接执行转账
//   - 恢复时：根据用户的审批结果决定执行或拒绝转账
//
// 工作流结构：
// START -> validate -> risk_check_and_execute -> END
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.InvokableTool: 可调用的转账工具
//   - error: 创建过程中的错误
func NewTransferToolWithInternalInterrupt(ctx context.Context) (tool.InvokableTool, error) {
	// 创建转账工作流
	workflow := compose.NewWorkflow[*TransferInput, *TransferOutput]()

	// 节点 1：校验节点
	// 校验转账金额是否合法（必须大于 0）
	workflow.AddLambdaNode("validate", compose.InvokableLambda(func(ctx context.Context, input *TransferInput) (*validationResult, error) {
		fmt.Println("  [Workflow] Validating transfer...")
		if input.Amount <= 0 {
			return &validationResult{Valid: false}, nil // 金额不合法
		}
		return &validationResult{
			Valid:       true,
			FromAccount: input.FromAccount,
			ToAccount:   input.ToAccount,
			Amount:      input.Amount,
		}, nil
	})).AddInput(compose.START) // 从 START 开始

	// 节点 2：风险审查与执行节点
	// 负责风险检查、触发内部审批中断、执行转账
	workflow.AddLambdaNode("risk_check_and_execute", compose.InvokableLambda(func(ctx context.Context, validation *validationResult) (*TransferOutput, error) {
		// 判断是否曾经中断过，并获取中断前保存的校验数据
		wasInterrupted, _, storedValidation := compose.GetInterruptState[*validationResult](ctx)

		if wasInterrupted {
			// 恢复执行模式：处理用户对风险审批的回应
			fmt.Println("  [Workflow] Resuming from interrupt...")
			isTarget, hasData, data := compose.GetResumeContext[*InternalApprovalResult](ctx)

			if !isTarget {
				// 恢复目标不是本节点（说明是外层审批中断）：重新触发内部中断
				fmt.Println("  [Workflow] Not resume target, re-interrupting...")
				return nil, compose.StatefulInterrupt(ctx, &InternalApprovalInfo{
					Step:    "risk_check",
					Message: fmt.Sprintf("High-value transfer of $%.2f requires risk team approval", storedValidation.Amount),
				}, storedValidation)
			}

			// 恢复目标是本节点但缺少审批数据
			if !hasData {
				return nil, fmt.Errorf("resumed without approval data")
			}

			// 风险团队拒绝
			if !data.Approved {
				return &TransferOutput{
					Status:  "rejected",
					Message: fmt.Sprintf("Transfer rejected by risk team: %s", data.Comment),
				}, nil
			}

			// 风险团队批准，执行转账
			fmt.Printf("  [Workflow] Risk team approved with comment: %s\n", data.Comment)
			fmt.Println("  [Workflow] Executing transfer...")
			return &TransferOutput{
				TransactionID: "TXN-12345",
				Status:        "completed",
				Message:       fmt.Sprintf("Transfer of $%.2f completed (risk approved)", storedValidation.Amount),
				FromBalance:   10000 - storedValidation.Amount, // 转出后余额
				ToBalance:     5000 + storedValidation.Amount,  // 转入后余额
			}, nil
		}

		// 首次执行模式：检查校验结果
		if !validation.Valid {
			return &TransferOutput{
				Status:  "rejected",
				Message: "Invalid transfer: validation failed",
			}, nil
		}

		// 执行风险检查
		fmt.Println("  [Workflow] Performing risk check...")
		if validation.Amount > 1000 {
			// 高额转账（>$1000）：触发内部风险审批中断
			fmt.Println("  [Workflow] High-value transfer detected, triggering INTERNAL interrupt...")
			return nil, compose.StatefulInterrupt(ctx, &InternalApprovalInfo{
				Step:    "risk_check",
				Message: fmt.Sprintf("High-value transfer of $%.2f requires risk team approval", validation.Amount),
			}, validation)
		}

		// 低额转账：直接执行
		fmt.Println("  [Workflow] Low-value transfer, executing directly...")
		return &TransferOutput{
			TransactionID: "TXN-12345",
			Status:        "completed",
			Message:       fmt.Sprintf("Transfer of $%.2f completed", validation.Amount),
			FromBalance:   10000 - validation.Amount,
			ToBalance:     5000 + validation.Amount,
		}, nil
	})).AddInput("validate") // 输入来自校验节点

	// 设置工作流结束节点
	workflow.End().AddInput("risk_check_and_execute")

	// 将工作流封装为可调用的图工具
	return graphtool.NewInvokableGraphTool[*TransferInput, *TransferOutput](
		workflow,
		"transfer_funds", // 工具名称
		"Transfer funds between accounts. High-value transfers (>$1000) require internal risk approval.", // 工具描述
	)
}

// main 函数是程序的入口点，演示嵌套中断机制。
//
// 功能说明：
// 1. 创建转账工具，并用审批包装器包裹（外层中断）
// 2. 工作流内部有独立的风险审批中断（内层中断）
// 3. 执行 $1500 转账（同时触发两层中断）
// 4. 每次中断后等待用户输入 Y/N，然后恢复执行
// 5. 统计并输出中断次数
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建带内部中断的转账工具
	innerTool, err := NewTransferToolWithInternalInterrupt(ctx)
	if err != nil {
		log.Fatalf("failed to create transfer tool: %v", err)
	}

	// 用审批包装器包裹转账工具（外层审批）
	transferTool := tool2.InvokableApprovableTool{InvokableTool: innerTool}

	// 创建 TransferAssistant 代理并绑定转账工具
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "TransferAssistant",
		Description: "An assistant that can transfer funds between accounts",
		// 指令：立即使用转账工具，大额转账还有内部风险审批
		Instruction: `You are a helpful banking assistant.
When the user wants to transfer funds, IMMEDIATELY use the transfer_funds tool without asking for confirmation.
All transfers require initial approval. High-value transfers (>$1000) also require internal risk team approval.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{transferTool}, // 绑定转账工具
			},
		},
	})
	if err != nil {
		log.Fatalf("failed to create agent: %v", err)
	}

	// 创建检查点存储和 Runner
	checkpointStore := store.NewInMemoryStore()
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
		CheckPointStore: checkpointStore,
	})

	// 定义转账查询（$1500 会触发内层风险审批）
	query := "Transfer $1500 from account A001 to account B002"

	// 打印示例说明
	fmt.Println("=== Nested Interrupt Test ===")
	fmt.Println()
	fmt.Println("This example tests:")
	fmt.Println("1. InvokableApprovableTool wraps InvokableGraphTool")
	fmt.Println("2. The inner workflow has its own interrupt (risk check)")
	fmt.Println("3. Both interrupts should work independently")
	fmt.Println()
	fmt.Printf("User Query: %s\n\n", query)

	// 使用检查点 ID 执行查询
	checkpointID := "nested-interrupt-test"
	iter := runner.Query(ctx, query, adk.WithCheckPointID(checkpointID))

	// 中断计数器
	interruptCount := 0

	// 循环处理中断与恢复
	for {
		// 处理当前迭代中的全部事件
		var lastEvent *adk.AgentEvent
		for {
			event, ok := iter.Next()
			if !ok {
				break
			}
			if event.Err != nil {
				log.Fatalf("error: %v", event.Err)
			}
			prints.Event(event)
			lastEvent = event
		}

		// 没有事件时结束循环
		if lastEvent == nil {
			break
		}

		// 如果发生中断，处理审批
		if lastEvent.Action != nil && lastEvent.Action.Interrupted != nil {
			interruptCount++
			fmt.Printf("\n--- Interrupt #%d detected ---\n", interruptCount)

			// 获取中断 ID 和详细信息
			interruptID := lastEvent.Action.Interrupted.InterruptContexts[0].ID
			fmt.Printf("Interrupt ID: %s\n, Address: %v\n, Info: %v\n", interruptID,
				lastEvent.Action.Interrupted.InterruptContexts[0].Address,
				lastEvent.Action.Interrupted.InterruptContexts[0].Info)

			// 等待用户输入审批决定（Y/N）
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("\nYour decision (Y/N): ")
			scanner.Scan()
			input := strings.TrimSpace(scanner.Text())

			// 根据中断类型构造对应的审批结果
			var resumeData any
			if strings.ToUpper(input) == "Y" {
				if interruptCount == 1 {
					// 第 1 次中断是外层审批：使用 ApprovalResult
					resumeData = &tool2.ApprovalResult{Approved: true}
				} else {
					// 第 2 次中断是内部风险审批：使用 InternalApprovalResult
					resumeData = &InternalApprovalResult{Approved: true, Comment: "Risk approved by manager"}
				}
			} else {
				if interruptCount == 1 {
					// 第 1 次中断被拒绝：外层审批拒绝
					reason := "User rejected"
					resumeData = &tool2.ApprovalResult{Approved: false, DisapproveReason: &reason}
				} else {
					// 第 2 次中断被拒绝：内部风险审批拒绝
					resumeData = &InternalApprovalResult{Approved: false, Comment: "Risk team rejected"}
				}
			}

			fmt.Printf("\n--- Resuming (interrupt #%d) ---\n\n", interruptCount)

			// 使用审批结果恢复对话
			iter, err = runner.ResumeWithParams(ctx, checkpointID, &adk.ResumeParams{
				Targets: map[string]any{
					interruptID: resumeData, // 将审批结果关联到中断 ID
				},
			})
			if err != nil {
				log.Fatalf("failed to resume: %v", err)
			}
			continue // 继续循环处理恢复后的事件
		}

		break // 没有中断则结束循环
	}

	// 打印测试结果
	fmt.Printf("\n=== Test Complete (Total interrupts: %d) ===\n", interruptCount)
}
