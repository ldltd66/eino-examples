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

// 本文件演示 eino Workflow 的流式字段映射能力（场景6：Stream Field Mapping）。
//
// 与场景2的普通字段映射类似，但本示例使用流式（Stream）输入输出：
//   - 节点使用 TransformableLambda 接受 StreamReader 并返回 StreamReader
//   - 字段映射在流式场景中同样生效
//   - SetStaticValue 可以在流式输入中设置静态值
//
// 关键区别：
//   - 普通 Lambda 使用 InvokableLambda，处理完整的输入值
//   - 流式 Lambda 使用 TransformableLambda，处理 StreamReader
//   - 使用 schema.StreamReaderWithConvert 对流中的每个元素进行转换
//   - 使用 schema.ErrNoValue 表示当前 chunk 没有有效输出（跳过该 chunk）
//
// 本示例统计 Content 和 ReasoningContent 中字符 "o" 的出现次数。
// 输入是流式的 Message，输出是流式的 map[string]int。
//
// 执行流程：
//
//	START(Stream) → c1(TransformableLambda, 字段映射 Content→FullStr, 静态值 SubStr="o")
//	                                  → Stream(map[string]int) → END
//	START(Stream) → c2(TransformableLambda, 字段映射 ReasoningContent→FullStr, 静态值 SubStr="o")
//	                                  → Stream(map[string]int) → END
package main

import (
	"context"
	"io"
	"os"
	"strings"

	clc "github.com/cloudwego/eino-ext/callbacks/cozeloop"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/coze-dev/cozeloop-go"

	"github.com/cloudwego/eino-examples/internal/logs"
)

// main 演示 Workflow 的流式字段映射功能。
// 基于场景2（2_field_mapping）修改为流式版本。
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

	// counter 是流式 Lambda 的输入类型
	type counter struct {
		FullStr string // 待统计的完整字符串
		SubStr  string // 待统计的子串
	}

	// wordCounter 是一个 TransformableLambda，处理流式输入
	// 对流中的每个 chunk 统计 SubStr 在 FullStr 中的出现次数
	//
	// 关键点：
	//   1. 使用 StreamReaderWithConvert 对流中每个元素进行转换
	//   2. 静态值（SubStr）不一定在第一个 chunk 中到达，
	//      所以在 SubStr 到达前需要缓存 FullStr
	//   3. 使用 schema.ErrNoValue 表示当前 chunk 没有有效输出
	wordCounter := func(ctx context.Context, c *schema.StreamReader[counter]) (
		*schema.StreamReader[int], error,
	) {
		var subStr, cachedStr string
		return schema.StreamReaderWithConvert(c, func(co counter) (int, error) {
			if len(co.SubStr) > 0 {
				// 静态值已经到达，可以开始计数了
				// 将之前缓存的 FullStr 与当前 FullStr 合并后计数
				subStr = co.SubStr
				fullStr := cachedStr + co.FullStr
				cachedStr = ""
				return strings.Count(fullStr, subStr), nil
			}

			if len(subStr) > 0 {
				// 静态值之前已到达，直接计数
				return strings.Count(co.FullStr, subStr), nil
			}
			// 静态值还未到达，缓存 FullStr 等待 SubStr
			cachedStr += co.FullStr
			return 0, schema.ErrNoValue // 返回 ErrNoValue 跳过该 chunk
		}), nil
	}

	// ========== 创建 Workflow ==========
	// 输入：流式的 *schema.Message
	// 输出：流式的 map[string]int
	wf := compose.NewWorkflow[*schema.Message, map[string]int]()

	// ========== 节点 c1：统计 Content 中 "o" 的出现次数 ==========
	wf.AddLambdaNode("c1", compose.TransformableLambda(wordCounter)).
		AddInput(compose.START,
			// 将 START 输出的 Content 字段映射到 c1 的 FullStr 字段
			compose.MapFields("Content", "FullStr")).
		// 为 SubStr 字段设置静态值 "o"（即使输入是流式的也能工作）
		SetStaticValue([]string{"SubStr"}, "o")

	// ========== 节点 c2：统计 ReasoningContent 中 "o" 的出现次数 ==========
	wf.AddLambdaNode("c2", compose.TransformableLambda(wordCounter)).
		AddInput(compose.START,
			// 将 START 输出的 ReasoningContent 字段映射到 c1 的 FullStr 字段
			compose.MapFields("ReasoningContent", "FullStr")).
		SetStaticValue([]string{"SubStr"}, "o")

	// ========== 连接到 END ==========
	wf.End().
		AddInput("c1", compose.ToField("content_count")).
		AddInput("c2", compose.ToField("reasoning_content_count"))

	// ========== 编译 Workflow ==========
	run, err := wf.Compile(context.Background())
	if err != nil {
		logs.Errorf("workflow compile error: %v", err)
		return
	}

	// ========== 使用 Transform 调用流式 Workflow ==========
	// Transform 接受 StreamReader 作为输入，返回 StreamReader 作为输出
	// 构造两个 Message 的流式输入：
	//   - 第一个：只有 ReasoningContent（"I need to say something meaningful"）
	//   - 第二个：只有 Content（"Hello world!"）
	result, err := run.Transform(context.Background(),
		schema.StreamReaderFromArray([]*schema.Message{
			{
				Role:             schema.Assistant,
				ReasoningContent: "I need to say something meaningful",
			},
			{
				Role:    schema.Assistant,
				Content: "Hello world!",
			},
		}))
	if err != nil {
		logs.Errorf("workflow run err: %v", err)
		return
	}

	// ========== 读取流式结果 ==========
	var contentCount, reasoningCount int
	for {
		chunk, err := result.Recv()
		if err != nil {
			if err == io.EOF {
				result.Close()
				break
			}

			logs.Errorf("workflow receive err: %v", err)
			return
		}

		logs.Infof("%v", chunk)
		// 累加每个 chunk 的计数结果
		contentCount += chunk["content_count"]
		reasoningCount += chunk["reasoning_content_count"]
	}

	// 预期结果：
	//   - content count: 2（"Hello world!" 中有 2 个 "o"）
	//   - reasoning count: 1（"I need to say something meaningful" 中有 1 个 "o"）
	logs.Infof("content count: %d", contentCount)
	logs.Infof("reasoning count: %d", reasoningCount)
}
