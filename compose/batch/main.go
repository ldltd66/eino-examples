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

// 本文件演示 BatchNode 组件的使用方式，通过多个场景展示
// 如何通过 Graph 或 Workflow 批量处理多个输入，支持可配置的并发度和中断/恢复。
//
// 业务场景：文档审核流水线
// 一个合规团队需要审核多个文档。每个文档经过自动化审核工作流，
// 其中高优先级文档需要人工审批。
//
// 场景列表：
//  1. 基本顺序处理 - 逐个处理文档（MaxConcurrency=0）
//  2. 并发处理 - 并行处理多个文档（MaxConcurrency>0）
//  3. 编译选项 - 在编译时配置内部工作流
//  4. 调用选项（回调） - 添加回调用于监控
//  5. 错误处理 - 处理单个任务产生的错误
//  6. 中断与恢复 - 人工在环（Human-in-the-loop）处理高优先级文档
//  7. 父级 Graph + Reduce - 在更大的流水线中集成 BatchNode
package main

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/compose/batch/batch"
)

// init 函数注册类型序列化名称，用于中断/恢复时的 checkpoint 持久化。
// compose 的序列化机制要求所有需要持久化的类型都必须先注册名称。
func init() {
	schema.RegisterName[ReviewRequest]("batch_example.ReviewRequest")
	schema.RegisterName[ReviewResult]("batch_example.ReviewResult")
	schema.RegisterName[*ApprovalDecision]("batch_example.ApprovalDecision")
	schema.RegisterName[[]ReviewRequest]("batch_example.ReviewRequestSlice")
	schema.RegisterName[[]ReviewResult]("batch_example.ReviewResultSlice")
}

// ReviewRequest 表示待审核的文档
type ReviewRequest struct {
	DocumentID string // 文档唯一标识符
	Content    string // 文档内容
	Priority   string // 优先级："high"、"medium"、"low"
}

// ReviewResult 包含文档审核的结果
type ReviewResult struct {
	DocumentID string    // 文档标识符
	Approved   bool      // 是否通过审核
	Score      float64   // 评分（0.0 ~ 1.0）
	Comments   string    // 审核评语
	ReviewedAt time.Time // 审核时间
}

// ReviewReport 聚合批量处理的结果，生成汇总报告
type ReviewReport struct {
	TotalDocuments   int            // 文档总数
	ApprovedCount    int            // 通过数
	RejectedCount    int            // 拒绝数
	AverageScore     float64        // 平均分
	HighPriorityPass int            // 高优先级通过数
	Results          []ReviewResult // 所有审核结果
	GeneratedAt      time.Time      // 报告生成时间
}

// ApprovalDecision 表示人工审批决定，用于中断恢复场景
type ApprovalDecision struct {
	Approved bool   // 是否批准
	Comments string // 审批意见
}

// BatchReviewInput 封装批量审核的输入，包含文档列表和批次名称
type BatchReviewInput struct {
	Documents []ReviewRequest // 待审核的文档列表
	BatchName string          // 批次名称（用于日志和追踪）
}

func main() {
	ctx := context.Background()

	fmt.Println("=== Document Review Pipeline Example ===")
	fmt.Println()

	// 依次执行所有场景
	fmt.Println("--- Scenario 1: Basic Sequential Processing ---")
	runBasicSequential(ctx) // 场景1：基本顺序处理
	fmt.Println()

	fmt.Println("--- Scenario 2: Concurrent Processing ---")
	runConcurrent(ctx) // 场景2：并发处理
	fmt.Println()

	fmt.Println("--- Scenario 3: With Compile Options ---")
	runWithCompileOptions(ctx) // 场景3：带编译选项
	fmt.Println()

	fmt.Println("--- Scenario 4: With Invoke Options (Callbacks) ---")
	runWithInvokeOptions(ctx) // 场景4：带调用选项（回调）
	fmt.Println()

	fmt.Println("--- Scenario 5: Normal Error Handling ---")
	runWithError(ctx) // 场景5：错误处理
	fmt.Println()

	fmt.Println("--- Scenario 6: Interrupt & Resume ---")
	runInterruptAndResume(ctx) // 场景6：中断与恢复
	fmt.Println()

	fmt.Println("--- Scenario 7: Parent Graph with Reduce Node ---")
	runParentGraphWithReduce(ctx) // 场景7：父级 Graph + Reduce
	fmt.Println()

	fmt.Println("=== All Scenarios Completed ===")
}

// createSampleDocuments 生成指定数量的测试文档，优先级按 high/medium/low 轮换。
//
// 参数：
//   - count：要生成的文档数量
//
// 返回：生成的文档切片
func createSampleDocuments(count int) []ReviewRequest {
	priorities := []string{"high", "medium", "low"}
	docs := make([]ReviewRequest, count)
	for i := 0; i < count; i++ {
		docs[i] = ReviewRequest{
			DocumentID: fmt.Sprintf("DOC-%03d", i+1),
			Content:    fmt.Sprintf("Document content for review #%d. This is a sample compliance document.", i+1),
			Priority:   priorities[i%len(priorities)],
		}
	}
	return docs
}

// createSimpleReviewWorkflow 创建一个基础的文档审核工作流。
// 包含一个 "analyze" Lambda 节点，模拟自动审核并生成随机评分。
//
// 流程：START → analyze（自动审核）→ END
//
// 返回：编译就绪的 Workflow
func createSimpleReviewWorkflow() *compose.Workflow[ReviewRequest, ReviewResult] {
	workflow := compose.NewWorkflow[ReviewRequest, ReviewResult]()

	workflow.AddLambdaNode("analyze", compose.InvokableLambda(func(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
		time.Sleep(50 * time.Millisecond) // 模拟处理耗时

		score := 0.5 + rand.Float64()*0.5 // 生成 0.5~1.0 之间的随机评分
		approved := score >= 0.7          // 评分 >= 0.7 则通过

		return ReviewResult{
			DocumentID: req.DocumentID,
			Approved:   approved,
			Score:      score,
			Comments:   fmt.Sprintf("Auto-reviewed document %s with priority %s", req.DocumentID, req.Priority),
			ReviewedAt: time.Now(),
		}, nil
	})).AddInput(compose.START)

	workflow.End().AddInput("analyze")

	return workflow
}

// ========== 场景1：基本顺序处理 ==========
// 演示 MaxConcurrency=0 的顺序执行模式。
// 所有文档依次处理，总耗时为各文档处理时间之和。
func runBasicSequential(ctx context.Context) {
	docs := createSampleDocuments(3)
	workflow := createSimpleReviewWorkflow()

	// MaxConcurrency=0 表示顺序处理：一次只处理一个文档
	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "SequentialReviewer",
		InnerTask:      workflow,
		MaxConcurrency: 0, // 顺序执行
	})

	start := time.Now()
	results, err := batchNode.Invoke(ctx, docs)
	elapsed := time.Since(start)

	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Printf("Processed %d documents sequentially in %v\n", len(results), elapsed)
	for _, r := range results {
		fmt.Printf("  - %s: approved=%v, score=%.2f\n", r.DocumentID, r.Approved, r.Score)
	}
}

// ========== 场景2：并发处理 ==========
// 演示 MaxConcurrency>0 的并行执行模式。
// 最多同时处理 MaxConcurrency 个文档，总耗时会显著减少。
func runConcurrent(ctx context.Context) {
	docs := createSampleDocuments(5)
	workflow := createSimpleReviewWorkflow()

	// MaxConcurrency=3 表示最多同时处理 3 个文档
	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "ConcurrentReviewer",
		InnerTask:      workflow,
		MaxConcurrency: 3, // 并发执行，最多 3 个并行任务
	})

	start := time.Now()
	results, err := batchNode.Invoke(ctx, docs)
	elapsed := time.Since(start)

	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Printf("Processed %d documents concurrently (max 3) in %v\n", len(results), elapsed)
	for _, r := range results {
		fmt.Printf("  - %s: approved=%v, score=%.2f\n", r.DocumentID, r.Approved, r.Score)
	}
}

// ========== 场景3：带编译选项 ==========
// 演示 InnerCompileOptions 用于在编译时配置内部工作流。
// 例如为内部工作流设置名称，方便调试和链路追踪。
func runWithCompileOptions(ctx context.Context) {
	docs := createSampleDocuments(3)
	workflow := createSimpleReviewWorkflow()

	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "NamedReviewer",
		InnerTask:      workflow,
		MaxConcurrency: 2,
		// 内部工作流的编译选项：为调试/追踪设置名称
		InnerCompileOptions: []compose.GraphCompileOption{
			compose.WithGraphName("SingleDocumentReviewWorkflow"),
		},
	})

	results, err := batchNode.Invoke(ctx, docs)
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Printf("Processed %d documents with named inner workflow\n", len(results))
	for _, r := range results {
		fmt.Printf("  - %s: approved=%v\n", r.DocumentID, r.Approved)
	}
}

// ========== 场景4：带调用选项（回调） ==========
// 演示通过 callbacks 实现批量级别的监控。
// 回调会在每个子任务的开始、结束和错误时触发。
func runWithInvokeOptions(ctx context.Context) {
	docs := createSampleDocuments(3)
	workflow := createSimpleReviewWorkflow()

	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "CallbackReviewer",
		InnerTask:      workflow,
		MaxConcurrency: 0,
	})

	// 创建回调处理器，用于监控每个子任务的执行
	handler := callbacks.NewHandlerBuilder().
		OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
			fmt.Printf("  [Callback] OnStart: %s/%s\n", info.Component, info.Name)
			return ctx
		}).
		OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
			fmt.Printf("  [Callback] OnEnd: %s/%s\n", info.Component, info.Name)
			return ctx
		}).
		OnErrorFn(func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			fmt.Printf("  [Callback] OnError: %s/%s - %v\n", info.Component, info.Name, err)
			return ctx
		}).
		Build()

	// 将回调处理器注入到上下文中
	ctxWithCallback := callbacks.InitCallbacks(ctx, nil, handler)

	results, err := batchNode.Invoke(ctxWithCallback, docs)
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Printf("Processed %d documents with callbacks\n", len(results))
}

// ========== 场景5：错误处理 ==========
// 演示 BatchNode 如何处理单个任务产生的错误。
// 当某个任务（如 DOC-002）的处理函数返回错误时，
// BatchNode 会将该错误包装后返回给调用方。
func runWithError(ctx context.Context) {
	workflow := compose.NewWorkflow[ReviewRequest, ReviewResult]()

	// 创建一个会在特定文档上失败的工作流
	workflow.AddLambdaNode("analyze", compose.InvokableLambda(func(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
		// 当文档 ID 为 DOC-002 时模拟验证失败
		if req.DocumentID == "DOC-002" {
			return ReviewResult{}, fmt.Errorf("validation failed for document %s: content too short", req.DocumentID)
		}
		return ReviewResult{
			DocumentID: req.DocumentID,
			Approved:   true,
			Score:      0.9,
			Comments:   "Passed validation",
			ReviewedAt: time.Now(),
		}, nil
	})).AddInput(compose.START)

	workflow.End().AddInput("analyze")

	docs := createSampleDocuments(3)
	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "ErrorHandlingReviewer",
		InnerTask:      workflow,
		MaxConcurrency: 0,
	})

	results, err := batchNode.Invoke(ctx, docs)
	if err != nil {
		fmt.Printf("Expected error occurred: %v\n", err)
		return
	}

	fmt.Printf("Results: %v\n", results)
}

// ========== 场景6：中断与恢复 ==========
// 演示 Human-in-the-loop 工作流，使用 compose.Interrupt 和 compose.BatchResumeWithData。
//
// 执行流程：
//  1. 首次调用：高优先级文档触发中断，等待人工审批
//  2. 提取中断上下文，获取文档 ID
//  3. 使用 BatchResumeWithData 携带审批决定恢复执行
//  4. 被中断的任务用人工决策完成处理
//
// 关键 API：
//   - compose.Interrupt：中断当前节点的执行，保存上下文
//   - compose.GetInterruptState：检查是否为恢复调用
//   - compose.GetResumeContext：获取恢复时携带的数据
//   - compose.ExtractInterruptInfo：从错误中提取中断信息
//   - compose.BatchResumeWithData：准备批量恢复的上下文
func runInterruptAndResume(ctx context.Context) {
	innerWorkflow := compose.NewWorkflow[ReviewRequest, ReviewResult]()

	innerWorkflow.AddLambdaNode("analyze", compose.InvokableLambda(func(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
		if req.Priority == "high" {
			// 检查是否为之前中断的恢复调用
			wasInterrupted, _, _ := compose.GetInterruptState[any](ctx)
			if !wasInterrupted {
				// 首次运行：高优先级文档触发中断
				fmt.Printf("    Document %s requires human review (high priority)\n", req.DocumentID)
				return ReviewResult{}, compose.Interrupt(ctx, map[string]string{
					"document_id": req.DocumentID,
					"reason":      "High priority document requires human approval",
				})
			}

			// 恢复路径：检查是否携带了审批决定
			isResumeTarget, hasData, decision := compose.GetResumeContext[*ApprovalDecision](ctx)
			if isResumeTarget && hasData && decision != nil {
				fmt.Printf("    Document %s resumed with decision: approved=%v\n", req.DocumentID, decision.Approved)
				return ReviewResult{
					DocumentID: req.DocumentID,
					Approved:   decision.Approved,
					Score:      1.0,
					Comments:   fmt.Sprintf("Human review: %s", decision.Comments),
					ReviewedAt: time.Now(),
				}, nil
			}

			// 仍在等待决策
			return ReviewResult{}, compose.Interrupt(ctx, map[string]string{
				"document_id": req.DocumentID,
				"reason":      "Still waiting for human approval",
			})
		}

		// 非高优先级：自动通过
		return ReviewResult{
			DocumentID: req.DocumentID,
			Approved:   true,
			Score:      0.85,
			Comments:   "Auto-approved (non-high priority)",
			ReviewedAt: time.Now(),
		}, nil
	})).AddInput(compose.START)

	innerWorkflow.End().AddInput("analyze")

	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "InterruptReviewer",
		InnerTask:      innerWorkflow,
		MaxConcurrency: 0,
	})

	// 将 BatchNode 包装在父级 Graph 中，以支持正确的中断处理
	parentGraph := compose.NewGraph[[]ReviewRequest, []ReviewResult]()
	_ = parentGraph.AddLambdaNode("batch_review", compose.InvokableLambda(func(ctx context.Context, inputs []ReviewRequest) ([]ReviewResult, error) {
		return batchNode.Invoke(ctx, inputs)
	}))
	_ = parentGraph.AddEdge(compose.START, "batch_review")
	_ = parentGraph.AddEdge("batch_review", compose.END)

	// 使用内存 checkpoint store 进行状态持久化（生产环境应使用持久化存储）
	store := newMemoryCheckpointStore()
	runner, err := parentGraph.Compile(ctx,
		compose.WithGraphName("InterruptResumeDemo"),
		compose.WithCheckPointStore(store),
	)
	if err != nil {
		fmt.Printf("Failed to compile graph: %v\n", err)
		return
	}

	docs := []ReviewRequest{
		{DocumentID: "DOC-001", Content: "Content 1", Priority: "high"},
		{DocumentID: "DOC-002", Content: "Content 2", Priority: "medium"},
		{DocumentID: "DOC-003", Content: "Content 3", Priority: "high"},
		{DocumentID: "DOC-004", Content: "Content 4", Priority: "low"},
	}

	checkpointID := "interrupt-resume-demo-001"

	// 第一次调用：高优先级文档会触发中断
	fmt.Println("First invocation (will interrupt for high priority docs):")
	results, err := runner.Invoke(ctx, docs, compose.WithCheckPointID(checkpointID))
	if err != nil {
		// 从错误中提取中断信息
		info, infoOk := compose.ExtractInterruptInfo(err)
		if infoOk && len(info.InterruptContexts) > 0 {
			fmt.Printf("\n  Interrupt detected! Found %d interrupt context(s):\n", len(info.InterruptContexts))

			// 为每个中断准备恢复数据（审批决定）
			resumeData := make(map[string]any)
			for i, iCtx := range info.InterruptContexts {
				infoMap, _ := iCtx.Info.(map[string]string)
				docID := infoMap["document_id"]
				fmt.Printf("    %d. ID=%s\n", i+1, iCtx.ID)
				fmt.Printf("       Address=%v\n", iCtx.Address)
				fmt.Printf("       DocumentID=%s, Reason=%s\n", docID, infoMap["reason"])
				// 为每个中断项生成一个批准决策
				resumeData[iCtx.ID] = &ApprovalDecision{
					Approved: true,
					Comments: fmt.Sprintf("Approved by supervisor for %s", docID),
				}
			}

			// 使用 BatchResumeWithData 携带审批决定恢复执行
			fmt.Println("\n  Resuming with approval decisions...")
			resumeCtx := compose.BatchResumeWithData(ctx, resumeData)
			results, err = runner.Invoke(resumeCtx, nil, compose.WithCheckPointID(checkpointID))
			if err != nil {
				fmt.Printf("  Resume error: %v\n", err)
				return
			}

			fmt.Println("\n  Final results after resume:")
			for _, r := range results {
				fmt.Printf("    - %s: approved=%v, comments=%s\n", r.DocumentID, r.Approved, r.Comments)
			}
			return
		}
		fmt.Printf("Error: %v\n", err)
		return
	}

	fmt.Println("\nFinal results:")
	for _, r := range results {
		fmt.Printf("  - %s: approved=%v, comments=%s\n", r.DocumentID, r.Approved, r.Comments)
	}
}

// memoryCheckpointStore 是用于演示的简单内存 checkpoint 存储。
// 实现了 compose.CheckPointStore 接口，数据存储在 map 中。
// 注意：生产环境应使用 Redis、数据库等持久化存储。
type memoryCheckpointStore struct {
	mu   sync.RWMutex      // 读写锁，保证并发安全
	data map[string][]byte // checkpoint ID -> 序列化后的数据
}

// newMemoryCheckpointStore 创建并返回一个新的内存 checkpoint 存储实例。
func newMemoryCheckpointStore() *memoryCheckpointStore {
	return &memoryCheckpointStore{
		data: make(map[string][]byte),
	}
}

// Get 根据 checkpoint ID 获取存储的数据。
func (m *memoryCheckpointStore) Get(_ context.Context, id string) ([]byte, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.data[id]
	return data, ok, nil
}

// Set 根据 checkpoint ID 存储数据。
func (m *memoryCheckpointStore) Set(_ context.Context, id string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[id] = data
	return nil
}

// ========== 场景7：父级 Graph + Reduce 节点 ==========
// 演示 BatchNode 作为更大流水线中的一个节点使用，
// 结合 WithInnerOptions 传递运行时选项和 Reduce 模式聚合结果。
//
// 流水线流程：
//
//	START → preprocess(预处理) → batch_review(批量审核) → reduce(汇总报告) → END
//
// 关键特性：
//   - BatchNode 嵌入在父级 Graph 中
//   - WithInnerOptions 将回调传递给每个内部任务
//   - Reduce 节点将批量结果聚合成汇总报告
func runParentGraphWithReduce(ctx context.Context) {
	innerWorkflow := createSimpleReviewWorkflow()

	batchNode := batch.NewBatchNode(&batch.NodeConfig[ReviewRequest, ReviewResult]{
		Name:           "BatchDocumentReviewer",
		InnerTask:      innerWorkflow,
		MaxConcurrency: 3,
		InnerCompileOptions: []compose.GraphCompileOption{
			compose.WithGraphName("SingleDocReview"),
		},
	})

	// 创建父级 Graph：输入 BatchReviewInput，输出 ReviewReport
	parentGraph := compose.NewGraph[BatchReviewInput, ReviewReport]()

	// 节点1：预处理 - 从批次输入中提取文档列表
	_ = parentGraph.AddLambdaNode("preprocess", compose.InvokableLambda(func(ctx context.Context, input BatchReviewInput) ([]ReviewRequest, error) {
		fmt.Printf("  Preprocessing batch '%s' with %d documents\n", input.BatchName, len(input.Documents))
		return input.Documents, nil
	}))

	// 节点2：批量审核 - 使用 BatchNode 处理所有文档，带进度追踪
	_ = parentGraph.AddLambdaNode("batch_review", compose.InvokableLambda(func(ctx context.Context, inputs []ReviewRequest) ([]ReviewResult, error) {
		fmt.Printf("  Starting batch review of %d documents\n", len(inputs))

		// 使用原子计数器追踪进度（并发安全）
		var completedCount int32
		totalCount := int32(len(inputs))

		// 创建进度追踪回调
		reviewProgressHandler := callbacks.NewHandlerBuilder().
			OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
				if info.Component == "Workflow" {
					current := atomic.AddInt32(&completedCount, 1)
					fmt.Printf("    [Progress] %d/%d documents reviewed\n", current, totalCount)
				}
				return ctx
			}).
			Build()

		// 使用 WithInnerOptions 将回调传递给每个内部任务
		return batchNode.Invoke(ctx, inputs,
			batch.WithInnerOptions(compose.WithCallbacks(reviewProgressHandler)),
		)
	}))

	// 节点3：Reduce - 将审核结果汇总为报告
	_ = parentGraph.AddLambdaNode("reduce", compose.InvokableLambda(func(ctx context.Context, results []ReviewResult) (ReviewReport, error) {
		fmt.Printf("  Reducing %d results into report\n", len(results))

		report := ReviewReport{
			TotalDocuments: len(results),
			Results:        results,
			GeneratedAt:    time.Now(),
		}

		// 遍历所有结果，统计通过/拒绝数量和总评分
		var totalScore float64
		for _, r := range results {
			totalScore += r.Score
			if r.Approved {
				report.ApprovedCount++
			} else {
				report.RejectedCount++
			}
		}

		if len(results) > 0 {
			report.AverageScore = totalScore / float64(len(results))
		}

		return report, nil
	}))

	// 连接节点形成流水线：preprocess → batch_review → reduce
	_ = parentGraph.AddEdge(compose.START, "preprocess")
	_ = parentGraph.AddEdge("preprocess", "batch_review")
	_ = parentGraph.AddEdge("batch_review", "reduce")
	_ = parentGraph.AddEdge("reduce", compose.END)

	runner, err := parentGraph.Compile(ctx, compose.WithGraphName("DocumentReviewPipeline"))
	if err != nil {
		fmt.Printf("Failed to compile parent graph: %v\n", err)
		return
	}

	// 构造输入：5 个文档的 Q4 合规审核批次
	input := BatchReviewInput{
		Documents: createSampleDocuments(5),
		BatchName: "Q4-Compliance-Review",
	}

	fmt.Println("Running document review pipeline:")
	report, err := runner.Invoke(ctx, input)
	if err != nil {
		fmt.Printf("Pipeline error: %v\n", err)
		return
	}

	// 输出汇总报告
	fmt.Println("\n=== Review Report ===")
	fmt.Printf("  Total Documents:  %d\n", report.TotalDocuments)
	fmt.Printf("  Approved:         %d\n", report.ApprovedCount)
	fmt.Printf("  Rejected:         %d\n", report.RejectedCount)
	fmt.Printf("  Average Score:    %.2f\n", report.AverageScore)
	fmt.Printf("  Generated At:     %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Println("\n  Individual Results:")
	for _, r := range report.Results {
		status := "✓"
		if !r.Approved {
			status = "✗"
		}
		fmt.Printf("    %s %s (score: %.2f)\n", status, r.DocumentID, r.Score)
	}
}
