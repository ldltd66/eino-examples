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
// 本文件是 integration-excel-agent 的示例入口。工作流程：
// 1. 组装 planexecute 代理（planner + executor + replanner，最多迭代 20 次）；
// 2. 将 planexecute 代理与 report 代理组合为顺序代理（SequentialAgent）；
// 3. 运行前创建工作目录（默认 playground/<uuid>，可由环境变量覆盖），
//    并将输入目录（EXCEL_AGENT_INPUT_DIR）中的文件复制到工作目录；
// 4. 扫描预览所有文件（xlsx 解析内容）写入 context 参数；
// 5. 向用户提问并以流式方式打印事件，最后结束 trace span。
//
// 环境变量：ARK_* / OPENAI_*（模型）；EXCEL_AGENT_INPUT_DIR、EXCEL_AGENT_WORK_DIR、
// EXCEL_AGENT_PYTHON_EXECUTABLE_PATH。
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/common/trace"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/agents/executor"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/agents/planner"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/agents/replanner"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/agents/report"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/generic"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/params"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/utils"
)

func main() {
	// Set your own query here. e.g.
	// query := schema.UserMessage("统计附件文件中推荐的小说名称及推荐次数，并将结果写到文件中。凡是带有《》内容都是小说名称，形成表格，表头为小说名称和推荐次数，同名小说只列一行，推荐次数相加")
	// query := schema.UserMessage("Count the recommended novel names and recommended times in the attachment file, and write the results into the file. The content with "" is the name of the novel, forming a table. The header is the name of the novel and the number of recommendations. The novels with the same name are listed in one row, and the number of recommendations is added")

	// 也可尝试用 csv 文件处理示例（略）

	// query := schema.UserMessage("读取 模拟出题.csv 中的表格内容，规范格式将题目、答案、解析、选项放在同一行，简答题只把答案写入解析即可")
	// query := schema.UserMessage("Read the table content in the 模拟出题.csv, put the question, answer, resolution and options in the same line in a standardized format, and simply write the answer into the resolution")

	query := schema.UserMessage("请帮我将 questions.csv 表格中的第一列提取到一个新的 csv 中")
	// query := schema.UserMessage("Please help me extract the first column in question.csv table into a new csv")

	ctx := context.Background()

	// 若配置了 trace 回调，则开启链路追踪
	traceCloseFn, startSpanFn := trace.AppendCozeLoopCallbackIfConfigured(ctx)
	defer traceCloseFn(ctx)

	// 组装 excel 代理
	agent, err := newExcelAgent(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// uuid 作为任务 ID，同时用于唯一化工作目录
	uuid := uuid.New().String()

	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})

	wd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	// 确定输入文件目录（默认 ./playground/input）
	var inputFileDir, workdir string
	if env := os.Getenv("EXCEL_AGENT_INPUT_DIR"); env != "" {
		inputFileDir = env
	} else {
		inputFileDir = filepath.Join(wd, "playground/input")
	}

	// 确定工作目录（默认 ./playground/<uuid>，可被环境变量覆盖）
	if env := os.Getenv("EXCEL_AGENT_WORK_DIR"); env != "" {
		workdir = filepath.Join(env, uuid)
	} else {
		workdir = filepath.Join(wd, "playground", uuid)
	}

	// 创建工作目录并将输入文件复制进去
	if err = os.Mkdir(workdir, 0o755); err != nil {
		log.Fatal(err)
	}

	if err = os.CopyFS(workdir, os.DirFS(inputFileDir)); err != nil {
		log.Fatal(err)
	}

	// 预览工作目录中的所有文件（xlsx 会解析首 20 行）
	previews, err := generic.PreviewPath(workdir)
	if err != nil {
		log.Fatal(err)
	}

	// 将输入目录、工作目录、文件预览、任务 ID 写入 context 参数
	ctx = params.InitContextParams(ctx)
	params.AppendContextParams(ctx, map[string]interface{}{
		params.FilePathSessionKey:            inputFileDir,
		params.WorkDirSessionKey:             workdir,
		params.UserAllPreviewFilesSessionKey: utils.ToJSONString(previews),
		params.TaskIDKey:                     uuid,
	})

	// 开启一条 trace span（span 类型为 plan-execute-replan）
	ctx, endSpanFn := startSpanFn(ctx, "plan-execute-replan", query)

	// 以流式方式运行代理
	iter := runner.Run(ctx, []*schema.Message{query})

	// 事件消费循环：持续记录最后一条（或最后一个流式）消息并打印事件
	var (
		lastMessage       adk.Message
		lastMessageStream *schema.StreamReader[adk.Message]
	)

	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Output != nil && event.Output.MessageOutput != nil {
			if lastMessageStream != nil {
				lastMessageStream.Close()
			}
			// 流式输出：复制一份留作最终总结，另一份用于打印
			if event.Output.MessageOutput.IsStreaming {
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

	// 用最后一条消息结束 trace span
	if lastMessage != nil {
		endSpanFn(ctx, lastMessage)
	} else if lastMessageStream != nil {
		msg, _ := schema.ConcatMessageStream(lastMessageStream)
		endSpanFn(ctx, msg)
	} else {
		endSpanFn(ctx, "finished without output message")
	}

	// 留出时间观察流式输出
	time.Sleep(time.Second * 30)
}

// newExcelAgent 组装整个 excel 代理：
// 先由 planexecute 编排 planner/executor/replanner，再串接 report 代理。
func newExcelAgent(ctx context.Context) (adk.Agent, error) {
	// 本地操作器：提供文件与命令操作能力
	operator := &LocalOperator{}

	// 规划者：将任务拆解为多步计划
	p, err := planner.NewPlanner(ctx, operator)
	if err != nil {
		return nil, err
	}

	// 执行者：按计划逐步执行
	e, err := executor.NewExecutor(ctx, operator)
	if err != nil {
		return nil, err
	}

	// 重规划者：根据执行结果判断是否继续/调整计划
	rp, err := replanner.NewReplanner(ctx, operator)
	if err != nil {
		return nil, err
	}

	// 组装 planexecute 主代理
	planExecuteAgent, err := planexecute.New(ctx, &planexecute.Config{
		Planner:       p,
		Executor:      e,
		Replanner:     rp,
		MaxIterations: 20,
	})
	if err != nil {
		return nil, err
	}

	// 报告代理：基于执行产物生成最终报告
	reportAgent, err := report.NewReportAgent(ctx, operator)
	if err != nil {
		return nil, err
	}

	// 顺序执行：先 planexecute，再生成报告
	agent, err := adk.NewSequentialAgent(ctx, &adk.SequentialAgentConfig{
		Name:        "SequentialAgent",
		Description: "sequential agent",
		SubAgents: []adk.Agent{
			planExecuteAgent, reportAgent,
		},
	})
	if err != nil {
		return nil, err
	}

	return agent, nil
}
