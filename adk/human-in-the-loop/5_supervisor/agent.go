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
// 本文件构建"金融主管 + 多子代理"的监督者（supervisor）体系，演示敏感操作需要人工审批：
// - rateLimitedModel：包装模型，可注入每次调用前 sleep 的延迟（用于演示并发/限速），
//   通过环境变量 RATE_LIMIT_DELAY_MS 控制；
// - buildAccountAgent：账户代理，负责查询余额（check_balance 工具）；
// - buildTransactionAgent：交易代理，负责资金转账（transfer_funds 工具），
//   该工具被包装成 InvokableApprovableTool，转账前触发人工审批中断；
// - buildFinancialSupervisor：主管代理，负责分发任务；通过 prebuilt/supervisor 组装
//   主管 + 账户代理 + 交易代理；主管配了 Exit 工具用于结束对话。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/adk/prebuilt/supervisor: 预置监督者多代理框架
// - github.com/cloudwego/eino/components/model: 模型接口
// - github.com/cloudwego/eino/components/tool: 工具接口与推断
// - github.com/cloudwego/eino/compose: 组合构建工具
// - github.com/cloudwego/eino/schema: 消息与工具信息类型
// - github.com/cloudwego/eino-examples/adk/common/{model,tool}: 通用模型与可审批工具
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/supervisor"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	commonModel "github.com/cloudwego/eino-examples/adk/common/model"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
)

// rateLimitedModel 包装一个 ToolCallingChatModel，在每次 Generate/Stream 之前
// 固定 sleep delay 时长，模拟模型调用限速（便于观察多轮/并发调用）。
type rateLimitedModel struct {
	m     model.ToolCallingChatModel // 被包装的原始模型
	delay time.Duration              // 每次调用前需要等待的时长
}

// WithTools 透传工具绑定，并保持限速包装。
func (r *rateLimitedModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	newM, err := r.m.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &rateLimitedModel{newM, r.delay}, nil
}

// Generate 在延迟指定时长后生成一次对话回复。
func (r *rateLimitedModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	time.Sleep(r.delay)
	return r.m.Generate(ctx, input, opts...)
}

// Stream 在延迟指定时长后流式生成对话回复。
func (r *rateLimitedModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	time.Sleep(r.delay)
	return r.m.Stream(ctx, input, opts...)
}

// getRateLimitDelay 从环境变量 RATE_LIMIT_DELAY_MS 读取限速延迟（毫秒）。
// 读取失败或未设置时返回 0（不限速）。
func getRateLimitDelay() time.Duration {
	delayMs := os.Getenv("RATE_LIMIT_DELAY_MS")
	if delayMs == "" {
		return 0
	}
	ms, err := strconv.Atoi(delayMs)
	if err != nil {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// newRateLimitedModel 创建一个模型，若设置了限速延迟则返回限速包装模型，否则用普通模型。
func newRateLimitedModel() model.ToolCallingChatModel {
	delay := getRateLimitDelay()
	if delay == 0 {
		return commonModel.NewChatModel()
	}
	return &rateLimitedModel{
		m:     commonModel.NewChatModel(),
		delay: delay,
	}
}

// buildAccountAgent 构建"账户代理"。
// 通过 check_balance 工具（模拟固定余额表）查询指定账户余额，只处理账户相关问题。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 账户代理
//   - error: 构建失败的错误
func buildAccountAgent(ctx context.Context) (adk.Agent, error) {
	m := newRateLimitedModel()

	// check_balance 工具入参：账户 ID
	type balanceReq struct {
		AccountID string `json:"account_id" jsonschema_description:"The account ID to check balance for"`
	}

	// check_balance 工具出参：账户 ID、余额、币种
	type balanceResp struct {
		AccountID string  `json:"account_id"`
		Balance   float64 `json:"balance"`
		Currency  string  `json:"currency"`
	}

	// 模拟余额表查询：查找失败返回默认余额
	checkBalance := func(ctx context.Context, req *balanceReq) (*balanceResp, error) {
		balances := map[string]float64{
			"checking": 5000.00,
			"savings":  15000.00,
			"main":     5000.00,
		}
		balance, ok := balances[req.AccountID]
		if !ok {
			balance = 1000.00
		}
		return &balanceResp{
			AccountID: req.AccountID,
			Balance:   balance,
			Currency:  "USD",
		}, nil
	}

	balanceTool, err := utils.InferTool("check_balance", "Check the balance of a specific account", checkBalance)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "account_agent",
		Description: "the agent responsible for checking account information and balances",
		Instruction: `You are an account information agent.

INSTRUCTIONS:
- Assist ONLY with account-related queries like checking balances
- Use the check_balance tool to get account information
- After you're done with your tasks, respond to the supervisor directly
- Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{balanceTool},
			},
		},
	})
}

// buildTransactionAgent 构建"交易代理"。
// 通过 transfer_funds 工具（模拟转账）执行资金转账；该工具被包装为
// InvokableApprovableTool，执行前会触发"需要人工审批"的中断（见 main.go 中的审批处理）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 交易代理
//   - error: 构建失败的错误
func buildTransactionAgent(ctx context.Context) (adk.Agent, error) {
	m := newRateLimitedModel()

	// transfer_funds 工具入参：源账户、目标账户、金额、币种
	type transferReq struct {
		FromAccount string  `json:"from_account" jsonschema_description:"Source account ID"`
		ToAccount   string  `json:"to_account" jsonschema_description:"Destination account ID"`
		Amount      float64 `json:"amount" jsonschema_description:"Amount to transfer"`
		Currency    string  `json:"currency" jsonschema_description:"Currency code (e.g., USD)"`
	}

	// transfer_funds 工具出参：交易凭证等结果信息
	type transferResp struct {
		TransactionID string  `json:"transaction_id"`
		Status        string  `json:"status"`
		FromAccount   string  `json:"from_account"`
		ToAccount     string  `json:"to_account"`
		Amount        float64 `json:"amount"`
		Currency      string  `json:"currency"`
		Message       string  `json:"message"`
	}

	// 模拟转账：直接返回"成功"结果
	transfer := func(ctx context.Context, req *transferReq) (*transferResp, error) {
		return &transferResp{
			TransactionID: "TXN-2025-001234",
			Status:        "completed",
			FromAccount:   req.FromAccount,
			ToAccount:     req.ToAccount,
			Amount:        req.Amount,
			Currency:      req.Currency,
			Message:       fmt.Sprintf("Successfully transferred %.2f %s from %s to %s", req.Amount, req.Currency, req.FromAccount, req.ToAccount),
		}, nil
	}

	transferTool, err := utils.InferTool("transfer_funds", "Transfer funds between accounts. This is a sensitive operation that requires user approval.", transfer)
	if err != nil {
		return nil, err
	}

	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "transaction_agent",
		Description: "the agent responsible for executing financial transactions like fund transfers",
		Instruction: `You are a transaction processing agent.

INSTRUCTIONS:
- Assist ONLY with transaction-related tasks like fund transfers
- Use the transfer_funds tool to execute transfers
- The transfer_funds tool requires user approval before execution
- After you're done with your tasks, respond to the supervisor directly
- Respond ONLY with the results of your work, do NOT include ANY other text.`,
		Model: m,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{
					// 包装为可审批工具：调用转账前会触发人工审批中断
					&tool2.InvokableApprovableTool{InvokableTool: transferTool},
				},
			},
		},
	})
}

// buildFinancialSupervisor 构建"金融主管"监督者：
// 主管代理负责分析请求并把任务分发给账户代理/交易代理（一次一个、不并行），
// 汇总结果后使用 Exit 工具结束；supervisor.New 把主管与两个子代理组装成监督者。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - adk.Agent: 监督者代理
//   - error: 构建失败的错误
func buildFinancialSupervisor(ctx context.Context) (adk.Agent, error) {
	m := newRateLimitedModel()

	sv, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "financial_supervisor",
		Description: "the supervisor agent responsible for coordinating financial tasks",
		Instruction: `You are a financial advisor supervisor managing two agents:

- an account_agent: Assign account-related tasks to this agent (checking balances, account info)
- a transaction_agent: Assign transaction-related tasks to this agent (fund transfers, payments)

INSTRUCTIONS:
- Analyze the user's request and delegate to the appropriate agent
- For requests involving both checking balances AND making transfers, first delegate to account_agent, then to transaction_agent
- Assign work to one agent at a time, do not call agents in parallel
- Do not do any work yourself - always delegate to the appropriate agent
- After all tasks are complete, summarize the results for the user`,
		Model: m,
		Exit:  &adk.ExitTool{}, // 主管可主动结束对话
	})
	if err != nil {
		return nil, err
	}

	accountAgent, err := buildAccountAgent(ctx) // 账户子代理
	if err != nil {
		return nil, err
	}
	transactionAgent, err := buildTransactionAgent(ctx) // 交易子代理
	if err != nil {
		return nil, err
	}

	// 组装监督者：主管 + 两个子代理
	return supervisor.New(ctx, &supervisor.Config{
		Supervisor: sv,
		SubAgents:  []adk.Agent{accountAgent, transactionAgent},
	})
}
