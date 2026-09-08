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
// 本文件是"深度代理（deep agent）"示例的程序入口，用于处理 Excel/CSV 等文件任务：
// 1. 将指定查询（默认提取 questions.csv 第一列）转换为 deep 代理可处理的输入；
// 2. 用 UUID 创建唯一任务 ID，初始化代码代理（CodeAgent）与网络搜索代理（WebSearchAgent）
//    并用 deep.New 组装为 deep 代理（最多 100 轮）；
// 3. 将输入文件目录复制到 playground/<taskID> 工作目录，生成文件预览，
//    并把工作目录、预览信息等写入 context 参数；
// 4. 运行查询并消费事件（支持流式输出），最后用 endSpanFn 记录最后输出消息；
// 5. 本文件还定义了 LocalOperator，为 deep 代理提供本地文件/命令行操作能力。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk、adk/prebuilt/deep: ADK 与深度代理实现
// - github.com/cloudwego/eino/components/tool、compose、schema: 工具、工具节点与消息格式
// - github.com/cloudwego/eino-examples/adk/multiagent/deep/{agents,generic,params,tools,utils}:
//   子代理、计划/提交结构、参数管理、文件工具与通用函数
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/deep"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/adk/multiagent/deep/agents"
	"github.com/cloudwego/eino-examples/adk/multiagent/deep/generic"
	"github.com/cloudwego/eino-examples/adk/multiagent/deep/params"
	"github.com/cloudwego/eino-examples/adk/multiagent/deep/tools"
	"github.com/cloudwego/eino-examples/adk/multiagent/deep/utils"
)

func main() {
	// 替换为你自己的查询，例如：
	// query := schema.UserMessage("统计附件文件中推荐的小说名称及推荐次数，并将结果写到文件中。凡是带有《》内容都是小说名称，形成表格，表头为小说名称和推荐次数，同名小说只列一行，推荐次数相加")

	query := schema.UserMessage("请帮我将 questions.csv 表格中的第一列提取到一个新的 csv 中")

	ctx := context.Background()

	// 若配置了 COZE 循环上传则开启 trace
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx)

	// 创建 deep 代理
	agent, err := newExcelAgent(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// 用 UUID 作为本次任务 ID
	id := uuid.New().String()

	// 初始化代理运行器（开启流式）
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})

	// 确定输入文件目录与工作目录
	wd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	var inputFileDir, workdir string
	if env := os.Getenv("EXCEL_AGENT_INPUT_DIR"); env != "" {
		inputFileDir = env
	} else {
		inputFileDir = filepath.Join(wd, "adk/multiagent/deep/playground/input")
	}

	if env := os.Getenv("EXCEL_AGENT_WORK_DIR"); env != "" {
		workdir = filepath.Join(env, id)
	} else {
		workdir = filepath.Join(wd, "adk/multiagent/deep/playground", id)
	}

	// 为本次任务创建独立工作目录
	if err = os.Mkdir(workdir, 0o755); err != nil {
		log.Fatal(err)
	}

	// 将输入文件目录内容复制到工作目录
	if err = os.CopyFS(workdir, os.DirFS(inputFileDir)); err != nil {
		log.Fatal(err)
	}

	// 生成工作目录中文件的预览信息（供代码代理读取）
	previews, err := generic.PreviewPath(workdir)
	if err != nil {
		log.Fatal(err)
	}

	// 把工作目录、任务 ID、文件预览等写入 context 参数
	ctx = params.InitContextParams(ctx)
	params.AppendContextParams(ctx, map[string]interface{}{
		params.FilePathSessionKey:            inputFileDir,
		params.WorkDirSessionKey:             workdir,
		params.UserAllPreviewFilesSessionKey: utils.ToJSONString(previews),
		params.TaskIDKey:                     id,
	})

	ctx, endSpanFn := startSpanFn(ctx, "plan-execute-replan", query)

	// 运行查询
	iter := runner.Run(ctx, []*schema.Message{query})

	var (
		lastMessage       adk.Message
		lastMessageStream *schema.StreamReader[adk.Message]
	)

	// 消费全部事件：记录最后一条输出消息（支持流式与非流式）
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Output != nil && event.Output.MessageOutput != nil {
			if lastMessageStream != nil {
				lastMessageStream.Close()
			}
			if event.Output.MessageOutput.IsStreaming {
				// 复制流并保留一份用于后续拼接
				cpStream := event.Output.MessageOutput.MessageStream.Copy(2)
				event.Output.MessageOutput.MessageStream = cpStream[0]
				lastMessage = nil
				lastMessageStream = cpStream[1]
			} else {
				lastMessage = event.Output.MessageOutput.Message
				lastMessageStream = nil
			}
		}
		prints.Event(event)
	}

	// 用最后一条输出消息结束 trace span
	if lastMessage != nil {
		endSpanFn(ctx, lastMessage)
	} else if lastMessageStream != nil {
		msg, _ := schema.ConcatMessageStream(lastMessageStream)
		endSpanFn(ctx, msg)
	} else {
		endSpanFn(ctx, "finished without output message")
	}

	// 等待所有 span 上传完成
	time.Sleep(time.Second * 30)
}

// newExcelAgent 构造 deep 代理：
// - 本地操作器 LocalOperator（提供文件读写与命令行执行能力）
// - ChatModel（最大 token 4096，temperature=0）
// - 两个子代理：CodeAgent（代码生成/执行）和 WebSearchAgent（网络搜索）
// - 入口级工具：read_file 和 tree（供代理在规划前预览文件）
func newExcelAgent(ctx context.Context) (adk.Agent, error) {
	operator := &LocalOperator{}

	cm, err := utils.NewChatModel(ctx,
		utils.WithMaxTokens(4096),
		utils.WithTemperature(float32(0)),
		utils.WithTopP(float32(0)),
	)
	if err != nil {
		return nil, err
	}

	// 创建子代理
	ca, err := agents.NewCodeAgent(ctx, operator)
	if err != nil {
		return nil, err
	}
	wa, err := agents.NewWebSearchAgent(ctx)
	if err != nil {
		return nil, err
	}

	// 组装 deep 代理（最多 100 轮）
	deepAgent, err := deep.New(ctx, &deep.Config{
		Name:        "ExcelAgent",
		Description: "an agent for excel task",
		ChatModel:   cm,
		SubAgents:   []adk.Agent{ca, wa},
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{
					tools.NewWrapTool(tools.NewReadFileTool(operator), nil, nil),
					tools.NewWrapTool(tools.NewTreeTool(operator), nil, nil),
				},
			},
		},
		MaxIteration: 100,
	})
	if err != nil {
		return nil, err
	}

	return deepAgent, nil
}
