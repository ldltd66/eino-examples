/*
 * Copyright 2024-2026 CloudWeGo Authors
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

// ============================================================
// 本文件演示 eino Graph 的 State（局部状态）功能（graph/state 示例）。
//
// 场景：多轮翻译助手
// 循环执行 "翻译 → 审校"，直到质量达标或达到最大轮数。
//
// State 的核心价值：
// Branch 的分支条件函数中可以基于 State 做有状态的决策，
// 而这种场景使用闭包变量（closure variable）是无法实现的，
// 因为 Branch 函数无法访问节点级别的闭包变量。
//
// 执行流程：
//
//	START → translate ──→ review ──→ Branch(质量达标?) ──→ END
//	          ↑                          │ 否
//	          └──────────────────────────┘
//
// State 访问方式有两种：
//   - 方式1: WithStatePreHandler / WithStatePostHandler
//     在节点执行的 前/后 自动传入 State，用于读取或修改
//   - 方式2: compose.ProcessState
//     在 Lambda 内部或 Branch 中手动获取 State
// ============================================================

package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino/compose"
)

// translateState 是翻译流程的局部状态结构体
type translateState struct {
	round   int      // 当前轮次编号（从 0 开始计数）
	history []string // 翻译历史记录（每次翻译的结果）
}

// 节点名称常量
const (
	nodeTranslate = "translate" // 翻译节点
	nodeReview    = "review"    // 审校节点
)

// newTranslateNode 创建翻译节点 Lambda。
// 演示【方式2】ProcessState：在 Lambda 内部主动获取 State。
//
// 该节点会从 State 中读取当前轮次和翻译历史，
// 将历史拼接到翻译结果中，实现上下文相关的翻译。
//
// 返回：翻译节点 Lambda
func newTranslateNode() *compose.Lambda {
	return compose.InvokableLambda(func(ctx context.Context, in string) (string, error) {
		var roundNum int
		var historyStr string

		// 通过 ProcessState 手动获取 State 数据
		if err := compose.ProcessState[*translateState](ctx, func(ctx context.Context, s *translateState) error {
			roundNum = s.round
			if len(s.history) > 0 {
				historyStr = "\n\nPrevious translations:\n" + strings.Join(s.history, "\n")
			}
			return nil
		}); err != nil {
			return "", err
		}

		// 生成带历史上下文的翻译结果
		return fmt.Sprintf("[Round %d translation]%s\n  %s", roundNum, historyStr, mockTranslate(in)), nil
	})
}

// newReviewNode 创建审校节点 Lambda。
// 该节点对翻译结果进行"审校"（在本示例中是添加 [reviewed] 标记）。
//
// 返回：审校节点 Lambda
func newReviewNode() *compose.Lambda {
	return compose.InvokableLambda(func(ctx context.Context, in string) (string, error) {
		return mockReview(in), nil
	})
}

// roundIncrement 是 roundIncrement 的 State 前处理函数。
// 演示【方式1】WithStatePreHandler：节点执行前自动修改 State。
//
// 在 translate 节点执行【之前】调用，将轮次加 1。
//
// 参数：
//   - ctx：上下文
//   - in：节点的输入
//   - state：当前 State（会被修改）
//
// 返回：原样返回输入
func roundIncrement(ctx context.Context, in string, state *translateState) (string, error) {
	state.round++
	fmt.Printf("  [State] round incremented to %d\n", state.round)
	return in, nil
}

// saveHistory 是 State 后处理函数。
// 演示【方式1】WithStatePostHandler：节点执行后自动修改 State。
//
// 在 review 节点执行【之后】调用，将审校结果追加到翻译历史。
//
// 参数：
//   - ctx：上下文
//   - out：节点的输出
//   - state：当前 State（会被修改）
//
// 返回：原样返回输出
func saveHistory(ctx context.Context, out string, state *translateState) (string, error) {
	state.history = append(state.history, out)
	fmt.Printf("  [State] history saved, total %d entries\n", len(state.history))
	return out, nil
}

// qualityBranch 是分支条件函数，决定继续翻译还是结束。
//
// ★ State 最不可替代的场景：Branch 条件函数中通过 ProcessState 读取 State。
// 闭包变量在 Branch 中不可访问，State 是唯一能在分支决策中使用状态的途径。
//
// 逻辑：
//   - 如果质量 >= 6 分 或 轮次 >= 3 → 进入 END
//   - 否则 → 回到 translate 节点继续翻译（构成循环）
//
// 参数：
//   - ctx：上下文
//   - out：review 节点的输出
//
// 返回：目标节点名称（compose.END 或 "translate"）
func qualityBranch(ctx context.Context, out string) (string, error) {
	var next string
	// 通过 ProcessState 读取 State，获取轮次信息做出决策
	if err := compose.ProcessState[*translateState](ctx, func(ctx context.Context, s *translateState) error {
		quality := mockQualityCheck(out)
		fmt.Printf("  [Branch] round=%d, quality=%d/10\n", s.round, quality)

		if quality >= 6 || s.round >= 3 {
			next = compose.END
			fmt.Printf("  [Branch] → END\n")
		} else {
			next = nodeTranslate
			fmt.Printf("  [Branch] → translate\n")
		}
		return nil
	}); err != nil {
		return "", err
	}
	return next, nil
}

// buildGraph 构建翻译 Graph 并编译。
//
// Graph 结构：
//
//	START → translate → review → Branch
//	                                    │ 否 → translate (循环)
//	                                    │ 是 → END
//
// 参数：
//   - ctx：上下文
//
// 返回：编译好的 Runnable 和可能的错误
func buildGraph(ctx context.Context) (compose.Runnable[string, string], error) {
	// 定义 State 生成函数：每次调用都会创建新的 State 实例
	genState := func(ctx context.Context) *translateState { return &translateState{} }

	// 创建 Graph，传入 State 生成函数
	g := compose.NewGraph[string, string](compose.WithGenLocalState(genState))

	// 添加 translate 节点，注册 State 前处理函数（先递增轮次）
	g.AddLambdaNode(nodeTranslate, newTranslateNode(),
		compose.WithStatePreHandler(roundIncrement))

	// 添加 review 节点，注册 State 后处理函数（保存翻译历史）
	g.AddLambdaNode(nodeReview, newReviewNode(),
		compose.WithStatePostHandler(saveHistory))

	// 在 review 节点后添加分支，根据质量决定下一步
	// 声明可能的分支目标：END 或 translate
	g.AddBranch(nodeReview, compose.NewGraphBranch(
		qualityBranch,
		map[string]bool{compose.END: true, nodeTranslate: true},
	))

	// 连接节点：START → translate → review
	g.AddEdge(compose.START, nodeTranslate)
	g.AddEdge(nodeTranslate, nodeReview)

	// 编译 Graph。WithMaxRunSteps(10) 限制最大迭代次数，防止死循环
	return g.Compile(ctx, compose.WithMaxRunSteps(10))
}

// mockTranslate 模拟翻译结果（将英文翻译为中文）。
func mockTranslate(in string) string {
	return "快速的棕色狐狸跳过了懒狗"
}

// mockReview 模拟审校结果（在翻译后追加 [reviewed] 标记）。
func mockReview(in string) string {
	return in + " [reviewed]"
}

// mockQualityCheck 模拟质量评分。
// 根据审校标记的出现次数估算质量：
//   - >= 3 次 → 9 分
//   - >= 2 次 → 7 分
//   - 其他   → 5 分
func mockQualityCheck(in string) int {
	reviewed := strings.Count(in, "[reviewed]")
	switch {
	case reviewed >= 3:
		return 9
	case reviewed >= 2:
		return 7
	default:
		return 5
	}
}

func main() {
	ctx := context.Background()

	// 编译 Graph
	run, err := buildGraph(ctx)
	if err != nil {
		fmt.Printf("Compile failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("=== Input: \"The quick brown fox jumps over the lazy dog\" ===")
	fmt.Println()

	// 调用 Graph，触发翻译循环
	result, err := run.Invoke(ctx, "The quick brown fox jumps over the lazy dog")
	if err != nil {
		fmt.Printf("Invoke failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n=== Final Result ===\n%s\n", result)
}
