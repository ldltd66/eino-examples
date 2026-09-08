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
// 本文件是"项目管理者（supervisor）集成"示例的程序入口，演示
// 研究 →（审查/编码）多子代理 + 多次中断/恢复的完整流程图：
// 1. 用环境变量初始化共享 ChatModel；
// 2. 创建 4 个子代理：ResearchAgent、CodeAgent、ReviewAgent、
//    以及作为监督者（Supervisor）的 ProjectManagerAgent；
// 3. 用 supervisor 框架把监督者与三个子代理组合成入口代理；
// 4. 运行查询："please give me a report about advantages of ..."
//    —— ResearchAgent 会因信息不足通过 ask_for_clarification 中断，
//    主循环在终端提示用户输入补充上下文，再通过
//    adk.WithToolOptions(agents.WithNewInput(nInput)) 恢复执行；
//    该循环支持多次中断/恢复（interrupted/finished 两个标志位），
//    直到入口代理完成（event.Action.Exit 或流结束）；
// 5. 本文件还实现了基于内存的 CheckPointStore（inMemoryStore），
//    用于在 Runner 中保存检查点，从而实现中断恢复。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/openai: OpenAI 兼容模型
// - github.com/cloudwego/eino/adk、adk/prebuilt/supervisor: ADK 与 supervisor 框架
// - github.com/cloudwego/eino/components/tool、compose: 工具与检查点存储
// - github.com/cloudwego/eino-examples/adk/common/prints: 事件打印
// - github.com/cloudwego/eino-examples/adk/multiagent/integration-project-manager/agents:
//   四个子代理与澄清工具实现
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/supervisor"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/cloudwego/eino-examples/adk/common/prints"
	"github.com/cloudwego/eino-examples/adk/multiagent/integration-project-manager/agents"
)

func main() {
	ctx := context.Background()

	// 为各代理初始化共享的 ChatModel（使用环境变量配置）
	tcm, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:  os.Getenv("OPENAI_API_KEY"),
		Model:   os.Getenv("OPENAI_MODEL"),
		BaseURL: os.Getenv("OPENAI_BASE_URL"),
		ByAzure: func() bool {
			return os.Getenv("OPENAI_BY_AZURE") == "true"
		}(),
	})
	if err != nil {
		log.Fatal(err)
	}

	// 初始化研究代理
	researchAgent, err := agents.NewResearchAgent(ctx, tcm)
	if err != nil {
		log.Fatal(err)
	}

	// 初始化编码代理
	codeAgent, err := agents.NewCodeAgent(ctx, tcm)
	if err != nil {
		log.Fatal(err)
	}

	// 初始化审查代理
	reviewAgent, err := agents.NewReviewAgent(ctx, tcm)
	if err != nil {
		log.Fatal(err)
	}

	// 初始化项目经理（监督者）代理
	s, err := agents.NewProjectManagerAgent(ctx, tcm)
	if err != nil {
		log.Fatal(err)
	}

	// 按 ADK supervisor 模式组合各代理：
	// 监督者 = 项目经理，子代理 = 研究员 / 编码员 / 审查员
	supervisorAgent, err := supervisor.New(ctx, &supervisor.Config{
		Supervisor: s,
		SubAgents:  []adk.Agent{researchAgent, codeAgent, reviewAgent},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 初始化代理运行器（开启流式、使用内存检查点存储）
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           supervisorAgent,
		EnableStreaming: true,
		CheckPointStore: newInMemoryStore(),
	})

	// 替换为你自己的查询
	// 使用下述查询时，researchAgent 会中断并在终端提示用户输入具体研究主题。
	query := "please give me a report about advantages of "
	checkpointID := "1"

	// researchAgent 可能需要用户多次输入信息，
	// 因此用 "interrupted" 与 "finished" 两个标志位支持多次中断/恢复。
	interrupted := false
	finished := false

	for !finished {
		var iter *adk.AsyncIterator[*adk.AgentEvent]

		if !interrupted {
			// 首次发起查询
			iter = runner.Query(ctx, query, adk.WithCheckPointID(checkpointID))
		} else {
			// 从中断点恢复：在终端请求用户补充上下文，
			// 并通过工具选项把新输入传给 ask_for_clarification 工具
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("\ninput additional context for web search: ")
			scanner.Scan()
			fmt.Println()
			nInput := scanner.Text()

			iter, err = runner.Resume(ctx, checkpointID, adk.WithToolOptions([]tool.Option{agents.WithNewInput(nInput)}))
			if err != nil {
				log.Fatal(err)
			}
		}

		interrupted = false

		// 消费本轮全部事件
		for {
			event, ok := iter.Next()
			if !ok {
				// 流结束：若未被中断则视为整体完成
				if !interrupted {
					finished = true
				}
				break
			}
			if event.Err != nil {
				log.Fatal(event.Err)
			}
			if event.Action != nil {
				// 检测到中断则置位，等待下一轮恢复
				if event.Action.Interrupted != nil {
					interrupted = true
				}
				// 入口代理显式退出即完成
				if event.Action.Exit {
					finished = true
				}
			}
			prints.Event(event)
		}
	}
}

// newInMemoryStore 构造一个基于内存的检查点存储。
func newInMemoryStore() compose.CheckPointStore {
	return &inMemoryStore{
		mem: map[string][]byte{},
	}
}

// inMemoryStore 用 map 实现 compose.CheckPointStore 接口，
// 以内存方式保存各检查点的序列化状态（仅用于演示）。
type inMemoryStore struct {
	mem map[string][]byte
}

// Set 保存指定 key 的检查点状态。
func (i *inMemoryStore) Set(ctx context.Context, key string, value []byte) error {
	i.mem[key] = value
	return nil
}

// Get 读取指定 key 的检查点状态，存在时返回 true。
func (i *inMemoryStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	v, ok := i.mem[key]
	return v, ok, nil
}
