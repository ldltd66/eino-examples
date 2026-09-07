/*
 * Copyright 2024 CloudWeGo Authors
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

// Package main 演示 eino 多智能体框架中的 Host-Specialists（主持人-专家）模式，
// 实现一个"个人日记"助手：宿主（Host）负责路由用户请求，三个专家（Specialist）分工协作：
//
//   - write_journal（写日记）：将用户的输入改写为一句日记文本，追加到当天日记文件
//   - view_journal_content（读日记）：流式返回当天日记文件的内容
//   - answer_with_journal（基于日记回答）：加载当天日记，让模型基于日记内容回答用户问题
//
// 运行方式：在命令行循环读写日记，输入 "exit" 退出。
// 本目录还演示了如何导出多智能体图为 Mermaid 拓扑图（非关键路径）。
package main

import (
	"bufio"
	"context"
	"io"
	"os"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/multiagent/host"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/devops/visualize"
)

func main() {
	openAIAPIKey := os.Getenv("OPENAI_API_KEY")
	openAIBaseURL := os.Getenv("OPENAI_BASE_URL")
	openAIModelName := os.Getenv("OPENAI_MODEL_NAME")

	ollamaBaseURL := os.Getenv("OLLAMA_BASE_URL")
	ollamaModel := os.Getenv("OLLAMA_MODEL")

	ctx := context.Background()
	h, err := newHost(ctx, openAIBaseURL, openAIAPIKey, openAIModelName)
	if err != nil {
		panic(err)
	}

	writer, err := newWriteJournalSpecialist(ctx, ollamaBaseURL, ollamaModel)
	if err != nil {
		panic(err)
	}

	reader, err := newReadJournalSpecialist(ctx)
	if err != nil {
		panic(err)
	}

	answerer, err := newAnswerWithJournalSpecialist(ctx, ollamaBaseURL, ollamaModel)
	if err != nil {
		panic(err)
	}

	hostMA, err := host.NewMultiAgent(ctx, &host.MultiAgentConfig{
		Host: *h,
		Specialists: []*host.Specialist{
			writer,
			reader,
			answerer,
		},
	})
	if err != nil {
		panic(err)
	}

	// export the graph via API and render mermaid (non-critical path)
	{
		anyG, opts := hostMA.ExportGraph()
		gen := visualize.NewMermaidGenerator("flow/agent/multiagent/host/journal")
		g := compose.NewGraph[[]*schema.Message, *schema.Message]()
		_ = g.AddGraphNode("host_multiagent", anyG, opts...)
		_ = g.AddEdge(compose.START, "host_multiagent")
		_ = g.AddEdge("host_multiagent", compose.END)
		_, _ = g.Compile(context.Background(), compose.WithGraphCompileCallbacks(gen))
	}

	cb := &logCallback{}

	for { // 多轮对话，除非用户输入了 "exit"，否则一直循环
		println("\n\nYou: ") // 提示轮到用户输入了

		var message string
		scanner := bufio.NewScanner(os.Stdin) // 获取用户在命令行的输入
		for scanner.Scan() {
			message += scanner.Text()
			break
		}

		if err := scanner.Err(); err != nil {
			panic(err)
		}

		if message == "exit" {
			return
		}

		msg := &schema.Message{
			Role:    schema.User,
			Content: message,
		}

		out, err := hostMA.Stream(ctx, []*schema.Message{msg}, host.WithAgentCallbacks(cb))
		if err != nil {
			panic(err)
		}

		println("\nAnswer:")

		for {
			msg, err := out.Recv()
			if err != nil {
				if err == io.EOF {
					break
				}
			}

			print(msg.Content)
		}

		out.Close()
	}
}

// logCallback 实现 Host 的切换回调，每当 Host 将任务"转交"给某个专家时打印切换信息。
type logCallback struct{}

// OnHandOff 在每次任务交接时被调用，打印目标专家名称与交接参数。
// 参数:
//   - ctx: 上下文
//   - info: 交接信息（目标 Agent 名称、交接参数）
//
// 返回值: 原样返回的上下文
func (l *logCallback) OnHandOff(ctx context.Context, info *host.HandOffInfo) context.Context {
	println("\nHandOff to", info.ToAgentName, "with argument", info.Argument)
	return ctx
}
