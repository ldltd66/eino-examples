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

// 本文件封装了 LLM 的同步生成和流式生成两个核心函数。
// 通过 Eino 的 ToolCallingChatModel 接口调用大语言模型，支持两种输出模式。

package main

import (
	"context"
	"log"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// generate 使用同步方式调用 LLM，等待模型完整生成回复后返回。
// 参数 in 为对话消息列表（通常包含系统消息和用户消息）。
// 返回值为模型生成的一条完整消息。
func generate(ctx context.Context, llm model.ToolCallingChatModel, in []*schema.Message) *schema.Message {
	result, err := llm.Generate(ctx, in)
	if err != nil {
		log.Fatalf("llm generate failed: %v", err)
	}
	return result
}

// stream 使用流式方式调用 LLM，返回一个消息流读取器。
// 调用方需要通过 StreamReader.Recv() 逐块获取模型生成的内容，直到收到 io.EOF。
// 适用于需要实时展示生成过程的场景。
func stream(ctx context.Context, llm model.ToolCallingChatModel, in []*schema.Message) *schema.StreamReader[*schema.Message] {
	result, err := llm.Stream(ctx, in)
	if err != nil {
		log.Fatalf("llm generate failed: %v", err)
	}
	return result
}
