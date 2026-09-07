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
// 本示例演示了如何结合使用 InvokableGraphTool（封装 compose.Workflow 工作流）、
// InvokableApprovableTool（人工审批包装器）和 Runner 的中断/恢复机制，
// 实现一个"订单处理需要人工审批确认"的完整流程。
//
// 订单处理工作流：
// a. 校验节点（validate）：验证订单（产品是否存在、数量是否合法）
// b. 价格计算节点（calculate_price）：根据数量和单价计算总价（满 10 件 9 折）
// c. 客户查询节点（lookup_customer）：根据客户 ID 查询客户信息
// d. 确认生成节点（generate_confirmation）：组装订单确认信息
// 其中 b 和 c 并行执行，都依赖 a 的结果。
//
// 人工审批机制：
// 订单工具被 InvokableApprovableTool 包装，工具调用前会触发中断，
// 用户在终端输入 Y/N 决定是否批准订单
// 批准后通过 Runner.ResumeWithParams 恢复对话，继续执行订单处理。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/compose: 组合构建工具（Workflow）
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
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/model"
	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/store"
	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
	"github.com/cloudwego/eino-examples/adk/common/tool/graphtool"
)

// OrderInput 定义订单处理工具的输入参数结构。
type OrderInput struct {
	CustomerID string `json:"customer_id" jsonschema_description:"Customer identifier"`        // 客户标识
	ProductID  string `json:"product_id" jsonschema_description:"Product identifier to order"` // 要订购的产品标识
	Quantity   int    `json:"quantity" jsonschema_description:"Number of items to order"`      // 订购数量
}

// OrderOutput 定义订单处理工具的最终输出结构。
type OrderOutput struct {
	OrderID      string  `json:"order_id"`      // 订单号
	Status       string  `json:"status"`        // 订单状态
	TotalPrice   float64 `json:"total_price"`   // 订单总价
	CustomerName string  `json:"customer_name"` // 客户姓名
	ProductName  string  `json:"product_name"`  // 产品名称
	Quantity     int     `json:"quantity"`      // 订购数量
	Message      string  `json:"message"`       // 确认消息
}

// validationResult 定义订单校验节点的输出。
type validationResult struct {
	Valid       bool    // 订单是否有效
	ProductName string  // 产品名称
	UnitPrice   float64 // 单价
	CustomerID  string  // 客户 ID
	Quantity    int     // 订购数量
}

// pricingResult 定义价格计算节点的输出。
type pricingResult struct {
	TotalPrice  float64 // 计算出的总价
	ProductName string  // 产品名称
	Quantity    int     // 订购数量
}

// customerInfo 定义客户信息查询节点的输出。
type customerInfo struct {
	CustomerName string // 客户姓名
	Email        string // 客户邮箱
	Address      string // 客户地址
}

// orderContext 定义确认生成节点的输入（合并价格和客户信息）。
type orderContext struct {
	Pricing  *pricingResult // 价格计算结果
	Customer *customerInfo  // 客户信息
}

// mockValidateOrder 模拟订单校验逻辑。
//
// 功能说明：
// 1. 检查产品是否存在于产品目录中（P100~P103）
// 2. 检查订购数量是否合法（1~100）
// 3. 返回校验结果（含产品名称、单价等信息，若有效）
//
// 参数：
//   - ctx: 上下文
//   - input: 订单输入
//
// 返回值：
//   - *validationResult: 校验结果
//   - error: 错误信息
func mockValidateOrder(ctx context.Context, input *OrderInput) (*validationResult, error) {
	time.Sleep(50 * time.Millisecond) // 模拟校验耗时

	// 模拟产品目录
	products := map[string]struct {
		name  string
		price float64
	}{
		"P100": {"Laptop Pro", 999.99},          // 笔记本电脑 Pro
		"P101": {"Wireless Mouse", 29.99},       // 无线鼠标
		"P102": {"Mechanical Keyboard", 149.99}, // 机械键盘
		"P103": {"4K Monitor", 499.99},          // 4K 显示器
	}

	// 检查产品是否存在
	product, exists := products[input.ProductID]
	if !exists {
		return &validationResult{Valid: false}, nil // 产品不存在，校验不通过
	}

	// 检查订购数量是否合法（1~100）
	if input.Quantity <= 0 || input.Quantity > 100 {
		return &validationResult{Valid: false}, nil // 数量不合法，校验不通过
	}

	// 校验通过，返回订单信息
	return &validationResult{
		Valid:       true,
		ProductName: product.name,
		UnitPrice:   product.price,
		CustomerID:  input.CustomerID,
		Quantity:    input.Quantity,
	}, nil
}

// mockCalculatePrice 模拟价格计算逻辑。
//
// 功能说明：
// 1. 计算总价 = 单价 × 数量
// 2. 数量达到 10 件时应用 9 折优惠
//
// 参数：
//   - ctx: 上下文
//   - validation: 订单校验结果
//
// 返回值：
//   - *pricingResult: 价格计算结果
//   - error: 错误信息
func mockCalculatePrice(ctx context.Context, validation *validationResult) (*pricingResult, error) {
	time.Sleep(30 * time.Millisecond) // 模拟计算耗时

	// 计算基础总价
	total := validation.UnitPrice * float64(validation.Quantity)

	// 数量 >= 10 时应用 9 折优惠
	if validation.Quantity >= 10 {
		total *= 0.9
	}

	return &pricingResult{
		TotalPrice:  total,
		ProductName: validation.ProductName,
		Quantity:    validation.Quantity,
	}, nil
}

// mockLookupCustomer 模拟客户信息查询逻辑。
//
// 功能说明：
// 1. 从客户表中查询客户信息（C001~C003）
// 2. 客户不存在时返回"未知客户"占位信息
//
// 参数：
//   - ctx: 上下文
//   - validation: 订单校验结果
//
// 返回值：
//   - *customerInfo: 客户信息
//   - error: 错误信息
func mockLookupCustomer(ctx context.Context, validation *validationResult) (*customerInfo, error) {
	time.Sleep(40 * time.Millisecond) // 模拟查询耗时

	// 模拟客户表
	customers := map[string]*customerInfo{
		"C001": {"Alice Johnson", "alice@example.com", "123 Main St, New York"},
		"C002": {"Bob Smith", "bob@example.com", "456 Oak Ave, Los Angeles"},
		"C003": {"Carol White", "carol@example.com", "789 Pine Rd, Chicago"},
	}

	// 查询客户
	customer, exists := customers[validation.CustomerID]
	if !exists {
		// 客户不存在时返回未知客户信息
		return &customerInfo{
			CustomerName: "Unknown Customer",
			Email:        "unknown@example.com",
			Address:      "Unknown Address",
		}, nil
	}

	return customer, nil
}

// NewOrderProcessingTool 创建并返回订单处理工具（process_order）。
//
// 功能说明：
// 使用 compose.Workflow 构建订单处理工作流：
// a. 校验节点：验证订单合法性
// b. 价格计算节点：计算总价（依赖校验结果）
// c. 客户查询节点：查询客户信息（依赖校验结果）
// d. 确认生成节点：合并价格和客户信息，生成订单确认（依赖 b 和 c）
// 其中 b 和 c 并行执行。
//
// 工作流结构：
// START -> validate -> calculate_price --┐
//
//	└-> lookup_customer --┼-> generate_confirmation -> END
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.InvokableTool: 可调用的订单处理工具
//   - error: 创建过程中的错误
func NewOrderProcessingTool(ctx context.Context) (tool.InvokableTool, error) {
	// 创建订单处理工作流
	workflow := compose.NewWorkflow[*OrderInput, *OrderOutput]()

	// 节点 1：校验节点
	// 校验订单合法性（产品存在、数量合法）
	workflow.AddLambdaNode("validate", compose.InvokableLambda(func(ctx context.Context, input *OrderInput) (*validationResult, error) {
		return mockValidateOrder(ctx, input)
	})).AddInput(compose.START) // 从 START 开始

	// 节点 2：价格计算节点（依赖校验节点）
	// 校验不通过时返回错误
	workflow.AddLambdaNode("calculate_price", compose.InvokableLambda(func(ctx context.Context, validation *validationResult) (*pricingResult, error) {
		if !validation.Valid {
			return nil, fmt.Errorf("invalid order: product not found or invalid quantity")
		}
		return mockCalculatePrice(ctx, validation)
	})).AddInput("validate") // 输入来自校验节点

	// 节点 3：客户查询节点（依赖校验节点）
	// 与价格计算节点并行执行
	workflow.AddLambdaNode("lookup_customer", compose.InvokableLambda(func(ctx context.Context, validation *validationResult) (*customerInfo, error) {
		return mockLookupCustomer(ctx, validation)
	})).AddInput("validate") // 输入来自校验节点

	// 节点 4：确认生成节点（依赖价格计算和客户查询节点）
	// 使用 ToField 将两个上游输出分别映射到 orderContext 的 Pricing 和 Customer 字段
	workflow.AddLambdaNode("generate_confirmation", compose.InvokableLambda(func(ctx context.Context, input *orderContext) (*OrderOutput, error) {
		// 生成订单号（基于时间戳取模）
		orderID := fmt.Sprintf("ORD-%d", time.Now().UnixNano()%1000000)

		// 组装订单确认信息
		return &OrderOutput{
			OrderID:      orderID,
			Status:       "confirmed",
			TotalPrice:   input.Pricing.TotalPrice,
			CustomerName: input.Customer.CustomerName,
			ProductName:  input.Pricing.ProductName,
			Quantity:     input.Pricing.Quantity,
			Message:      fmt.Sprintf("Order %s confirmed! %d x %s for %s. Total: $%.2f", orderID, input.Pricing.Quantity, input.Pricing.ProductName, input.Customer.CustomerName, input.Pricing.TotalPrice),
		}, nil
	})).AddInput("calculate_price", compose.ToField("Pricing")). // 价格结果映射到 Pricing 字段
									AddInput("lookup_customer", compose.ToField("Customer")) // 客户信息映射到 Customer 字段

	// 设置工作流结束节点
	workflow.End().AddInput("generate_confirmation")

	// 将工作流封装为可调用的图工具
	return graphtool.NewInvokableGraphTool[*OrderInput, *OrderOutput](
		workflow,
		"process_order", // 工具名称
		"Process a customer order. Validates the order, calculates pricing, looks up customer info, and generates a confirmation.", // 工具描述
	)
}

// main 函数是程序的入口点，演示带人工审批的订单处理流程。
//
// 功能说明：
// 1. 创建订单处理工具并用 InvokableApprovableTool 包装（增加审批功能）
// 2. 创建绑定审批工具的 OrderAssistant 代理
// 3. 执行订单查询，触发人工审批中断
// 4. 用户在终端输入 Y/N 决定是否批准
// 5. 通过 ResumeWithParams 恢复对话，继续执行订单处理
//
// 参数：无
// 返回值：无
func main() {
	// 创建背景上下文
	ctx := context.Background()

	// 创建订单处理工具
	innerTool, err := NewOrderProcessingTool(ctx)
	if err != nil {
		log.Fatalf("failed to create order tool: %v", err)
	}

	// 用审批包装器包裹订单工具，使每次工具调用都需人工审批
	orderTool := tool2.InvokableApprovableTool{InvokableTool: innerTool}

	// 创建 OrderAssistant 代理并绑定订单工具
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "OrderAssistant",
		Description: "An assistant that can process customer orders",
		// 指令：指导模型如何使用订单工具和有可用产品/客户
		Instruction: `You are a helpful order processing assistant.
When the user wants to place an order, use the process_order tool with the customer_id, product_id, and quantity.
Available products: P100 (Laptop Pro $999.99), P101 (Wireless Mouse $29.99), P102 (Mechanical Keyboard $149.99), P103 (4K Monitor $499.99).
Available customers: C001 (Alice), C002 (Bob), C003 (Carol).
All orders require human approval before processing.`,
		Model: model.NewChatModel(),
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{orderTool}, // 绑定带审批的订单工具
			},
		},
	})
	if err != nil {
		log.Fatalf("failed to create agent: %v", err)
	}

	// 创建检查点存储和 Runner
	// 检查点用于保存对话状态，支持中断后的恢复
	checkpointStore := store.NewInMemoryStore()
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		EnableStreaming: true,
		Agent:           agent,
		CheckPointStore: checkpointStore,
	})

	// 定义订单查询
	query := "Place an order for customer C001, product P100 (Laptop Pro), quantity 3"

	// 打印示例说明
	fmt.Println("=== Order Processing with Interrupt/Resume Example ===")
	fmt.Println()
	fmt.Println("This example demonstrates using InvokableGraphTool (with compose.Workflow)")
	fmt.Println("wrapped with InvokableApprovableTool for human-in-the-loop approval.")
	fmt.Println()
	fmt.Printf("User Query: %s\n\n", query)

	// 使用检查点 ID 执行查询
	checkpointID := "order-session-1"
	iter := runner.Query(ctx, query, adk.WithCheckPointID(checkpointID))

	// 处理事件，记录最后一个事件（用于判断是否发生中断）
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

	if lastEvent == nil {
		log.Fatal("no events received")
	}

	// 如果代理执行被中断（等待订单审批）
	if lastEvent.Action != nil && lastEvent.Action.Interrupted != nil {
		fmt.Println("\n--- Order requires approval ---")

		// 获取中断 ID（用于后续恢复）
		interruptID := lastEvent.Action.Interrupted.InterruptContexts[0].ID

		// 等待用户输入审批决定（Y/N）
		var approvalResult *tool2.ApprovalResult
		for {
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("\nYour decision (Y/N): ")
			scanner.Scan()
			input := strings.TrimSpace(scanner.Text())

			if strings.ToUpper(input) == "Y" {
				// 用户批准订单
				approvalResult = &tool2.ApprovalResult{Approved: true}
				break
			} else if strings.ToUpper(input) == "N" {
				// 用户拒绝订单，询问原因
				fmt.Print("Reason for rejection: ")
				scanner.Scan()
				reason := scanner.Text()
				approvalResult = &tool2.ApprovalResult{Approved: false, DisapproveReason: &reason}
				break
			}
			fmt.Println("Invalid input. Please enter Y or N.")
		}

		fmt.Println("\n--- Resuming order processing ---")

		// 使用审批结果恢复对话
		iter, err = runner.ResumeWithParams(ctx, checkpointID, &adk.ResumeParams{
			Targets: map[string]any{
				interruptID: approvalResult, // 将审批结果关联到中断 ID
			},
		})
		if err != nil {
			log.Fatalf("failed to resume: %v", err)
		}

		// 处理恢复后的响应事件
		for {
			event, ok := iter.Next()
			if !ok {
				break
			}
			if event.Err != nil {
				log.Fatalf("error after resume: %v", event.Err)
			}
			prints.Event(event)
		}
	}

	fmt.Println("\n=== Order Processing Complete ===")
}
