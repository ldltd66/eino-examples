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
// 本文件定义了 repeat_sections 工具，用于在超长报告写作任务中
// 快速积累对话上下文内容。该工具会重复给定的段落多次，
// 并通过会话值（SessionValue）统计工具被调用的次数。
//
// 主要功能：
// 1. 重复输出指定的标题和段落（默认重复 2 次）
// 2. 生成带编号的章节列表
// 3. 通过会话值记录工具累计调用次数，供代理跟踪进度
//
// 使用场景：
// 在 agent_with_summarization 示例中，代理以 ReAct 模式编辑超长报告时，
// 通过反复调用本工具积累内容，从而触发总结中间件对上下文进行压缩。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（会话值读写）
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具

package main

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// RepeatSectionsInput 定义 repeat_sections 工具的输入参数结构。
// 包含章节标题、需要重复的段落列表和重复次数。
type RepeatSectionsInput struct {
	Title       string   `json:"title" jsonschema_description:"Section title"`                                // 章节标题
	Paragraphs  []string `json:"paragraphs" jsonschema_description:"Paragraphs to be repeated"`               // 要重复的段落列表
	RepeatCount int      `json:"repeat_count" jsonschema_description:"Times to repeat paragraphs, default 2"` // 重复次数，默认 2
}

// NewRepeatSectionsTool 创建并返回 repeat_sections 工具。
//
// 功能说明：
// 创建一个可调用工具，用于快速积累对话上下文：
// 1. 将标题以 Markdown 二级标题格式（## ）输出
// 2. 将段落按"编号 + 内容"的格式重复指定的次数
// 3. 统计并记录工具在本会话中的累计调用次数
//
// 参数：
//   - 无
//
// 返回值：
//   - tool.InvokableTool: 可调用的段落重复工具
func NewRepeatSectionsTool() tool.InvokableTool {
	// 通过函数签名推断创建工具
	t, err := utils.InferTool(
		"repeat_sections", // 工具名称
		"Repeat given paragraphs to quickly accumulate context", // 工具描述
		// 工具的核心执行函数
		func(ctx context.Context, in *RepeatSectionsInput) (string, error) {
			// 如果重复次数小于等于 0，使用默认值 2
			if in.RepeatCount <= 0 {
				in.RepeatCount = 2
			}

			// 使用 strings.Builder 高效拼接输出内容
			var b strings.Builder

			// 写入标题（Markdown 二级标题格式）
			b.WriteString("## ")
			b.WriteString(in.Title)
			b.WriteString("\n")

			// 段落编号计数器（全局递增）
			idx := 0
			// 按指定的重复次数循环
			for i := 0; i < in.RepeatCount; i++ {
				// 依次输出每个段落
				for _, sec := range in.Paragraphs {
					// 写入段落编号
					b.WriteString(strconv.Itoa(idx + 1))
					b.WriteString(". ")
					// 写入段落内容
					b.WriteString(sec)
					b.WriteString("\n")
					idx++ // 编号递增
				}
			}

			// 读取会话中的累计工具调用次数
			// 会话值以 "_tool_call_count" 为 key 存储
			callCount := 0
			if v, ok := adk.GetSessionValue(ctx, "_tool_call_count"); ok {
				// 将存储的值转换为 int 类型
				if n, ok := v.(int); ok {
					callCount = n
				}
			}

			// 调用次数加 1
			callCount++

			// 更新会话中的累计调用次数
			adk.AddSessionValue(ctx, "_tool_call_count", callCount)

			// 在输出末尾追加当前的累计调用次数，供代理查看进度
			_, _ = fmt.Fprintf(&b, "Tool calls so far: %d", callCount)

			return b.String(), nil
		},
	)
	if err != nil {
		log.Fatalf("failed to create repeat_sections tool: %v", err)
	}
	return t
}
