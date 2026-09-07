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

// 本文件演示 eino Workflow 的字段映射能力（场景2：Field Mapping）。
//
// 字段映射允许精确控制数据在节点间的流转方式，包括：
//   - compose.MapFields(srcField, dstField)：单字段映射，将源字段映射到目标字段
//   - compose.MapFieldPaths(srcPath, dstPath)：路径映射，支持嵌套字段的映射
//   - compose.ToField(fieldName)：将完整输出映射到目标结构体的某个字段
//   - compose.FromField(fieldName)：从输入的某个字段提取数据作为节点输入
//
// 本示例构建一个统计工作流：
//   - 输入：包含 Message（消息体）和 SubStr（待统计子串）的 message 结构体
//   - c1 节点：统计 Message.Content 中 SubStr 出现的次数
//   - c2 节点：统计 Message.ReasoningContent 中 SubStr 出现的次数
//   - 输出：包含 "content_count" 和 "reasoning_content_count" 的 map
//
// 执行流程：
//
//	START ──MapFieldPaths(Message.Content→FullStr)──→ c1(wordCounter) ──ToField("content_count")──→ END
//	START ──MapFieldPaths(Message.ReasoningContent→FullStr)──→ c2(wordCounter) ──ToField("reasoning_content_count")──→ END
//	START ──MapFields(SubStr→SubStr)──→ c1
//	START ──MapFields(SubStr→SubStr)──→ c2
package main

import (
	"context"
	"os"
	"strings"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/internal/logs"
)

// main 演示 Workflow 的字段映射功能。
func main() {
	// ========== 初始化 CozeLoop 链路追踪 ==========
	cozeloopApiToken := os.Getenv("COZELOOP_API_TOKEN")
	cozeloopWorkspaceID := os.Getenv("COZELOOP_WORKSPACE_ID")

	ctx := context.Background()
	var handlers []callbacks.Handler
	if cozeloopApiToken != "" && cozeloopWorkspaceID != "" {
		client, err := cozeloop.NewClient(
			cozeloop.WithAPIToken(cozeloopApiToken),
			cozeloop.WithWorkspaceID(cozeloopWorkspaceID),
		)
		if err != nil {
			panic(err)
		}
		defer client.Close(ctx)
		handlers = append(handlers, clc.NewLoopHandler(client))
	}
	callbacks.AppendGlobalHandlers(handlers...)

	// counter 是 wordCounter Lambda 的输入类型
	// FullStr：待统计的完整字符串
	// SubStr：要统计出现次数的子串
	type counter struct {
		FullStr string // 需要进行字段映射，所以必须导出
		SubStr  string // 需要进行字段映射，所以必须导出
	}

	// wordCounter 统计 SubStr 在 FullStr 中出现的次数
	wordCounter := func(ctx context.Context, c counter) (int, error) {
		return strings.Count(c.FullStr, c.SubStr), nil
	}

	// message 是 Workflow 的输入类型
	type message struct {
		*schema.Message        // 嵌入消息体（包含 Content 和 ReasoningContent），需要导出
		SubStr          string // 待统计的子串，需要导出
	}

	// ========== 创建 Workflow ==========
	// 泛型参数 [message, map[string]any]：输入 message，输出 map
	wf := compose.NewWorkflow[message, map[string]any]()

	// ========== 节点 c1：统计 Content 中子串出现次数 ==========
	wf.AddLambdaNode("c1", compose.InvokableLambda(wordCounter)).
		AddInput(compose.START, // 从 START 连接到 c1，指定两个字段映射：
			// 1. MapFields：将 START 的 SubStr 字段映射到 c1 的 SubStr 字段
			compose.MapFields("SubStr", "SubStr"),
			// 2. MapFieldPaths：将 START 的嵌套路径 Message.Content 映射到 c1 的 FullStr 字段
			compose.MapFieldPaths([]string{"Message", "Content"}, []string{"FullStr"}))

	// ========== 节点 c2：统计 ReasoningContent 中子串出现次数 ==========
	wf.AddLambdaNode("c2", compose.InvokableLambda(wordCounter)).
		AddInput(compose.START,
			// 同样的 SubStr 映射
			compose.MapFields("SubStr", "SubStr"),
			// 不同的映射路径：Message.ReasoningContent → FullStr
			compose.MapFieldPaths([]string{"Message", "ReasoningContent"}, []string{"FullStr"}))

	// ========== 连接到 END ==========
	wf.End().
		// 将 c1 的完整输出映射到 END 输出的 "content_count" 字段
		AddInput("c1", compose.ToField("content_count")).
		// 将 c2 的完整输出映射到 END 输出的 "reasoning_content_count" 字段
		AddInput("c2", compose.ToField("reasoning_content_count"))

	// ========== 编译和调用 ==========
	run, err := wf.Compile(context.Background())
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// 构造输入：统计 "o" 在 "Hello world!" 和 "I need to say something meaningful" 中的出现次数
	result, err := run.Invoke(context.Background(), message{
		Message: &schema.Message{
			Role:             schema.Assistant,
			Content:          "Hello world!",
			ReasoningContent: "I need to say something meaningful",
		},
		SubStr: "o", // 统计字母 "o" 的出现次数
	})
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	// 预期结果：
	//   - content_count: 2（"Hello world!" 中有 2 个 "o"）
	//   - reasoning_content_count: 1（"I need to say something meaningful" 中有 1 个 "o"）
	logs.Infof("%v", result)
}
