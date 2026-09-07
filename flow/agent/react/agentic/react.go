/*
 * Copyright 2026 CloudWeGo Authors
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

package main

import (
	"context"
	"io"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// state 是 ReAct Agent 图的本地状态，在图的整个执行周期内跨节点、跨迭代持久存在。
// 字段说明:
//   - Messages: 累积的全部会话消息（含系统、用户、助手、工具结果等），
//     每个节点的 pre-handler 会将其追加进去，形成完整上下文
//   - ReturnDirectlyToolCallID: 当本轮调用了"命中即返回"的工具时，记录其 CallID，
//     供后续判断是否要跳过模型直接返回
type state struct {
	Messages                 []*schema.AgenticMessage
	ReturnDirectlyToolCallID string
}

func init() {
	// 注册 state 类型，使其能够参与图的序列化/图导出等场景
	schema.RegisterName[*state]("_eino_agentic_react_state")
}

// 图中主要节点的 key
const (
	nodeKeyTools = "tools"
	nodeKeyModel = "agentic_model"
)

// AgentConfig is the config for ReAct agent.
// AgentConfig 是构建 ReAct Agent 的配置。
type AgentConfig struct {
	// Model is the agentic model to be used for handling user messages with tool calling capability.
	// Model 是负责处理用户消息并具备工具调用能力的 Agentic 模型
	// （本示例使用 agenticark，即火山方舟的 Responses API 封装）
	Model model.AgenticModel

	// ToolsConfig is the config for tools node.
	// ToolsConfig 是工具节点的配置，包含装配的本地工具列表等
	ToolsConfig compose.ToolsNodeConfig

	// MaxStep.
	// default 12 of steps in pregel (node num + 10).
	// MaxStep 是图的最大运行步数（默认 12，即 pregel 的默认节点数 + 10），
	// 防止 ReAct 无限循环。
	MaxStep int `json:"max_step"`

	// Tools that will make agent return directly when the tool is called.
	// When multiple tools are called and more than one tool is in the return directly list, only the first one will be returned.
	// ToolReturnDirectly 指定"调用了某个工具后 Agent 直接返回"的工具集合。
	// 当一次调用中包含多个命中该集合的工具时，只取第一个生效。
	ToolReturnDirectly map[string]struct{}
}

// Agent is the ReAct agent.
// Agent 是手写的 ReAct Agent，内部封装了一个编译好的 compose 图。
type Agent struct {
	runnable         compose.Runnable[[]*schema.AgenticMessage, *schema.AgenticMessage] // 编译后的可运行图
	graph            *compose.Graph[[]*schema.AgenticMessage, *schema.AgenticMessage]   // 图结构本身，供导出用
	graphAddNodeOpts []compose.GraphAddNodeOpt                                          // 将本 Agent 作为子图加入其他图时需要携带的选项
}

// NewAgent creates a ReAct agent that feeds tool response into next round of Chat Model generation.
// NewAgent 构建一个 ReAct Agent：模型结果若含工具调用则进入工具节点，工具结果回填后再次调用模型，
// 直到模型不再调用工具为止。
//
// 图结构：
//
//	START -> agentic_model(模型节点) ->  分支:
//	    - 有工具调用 -> tools(工具节点) -> 分支:
//	        - ReturnDirectly 命中 -> direct_return(直接返回节点) -> END
//	        - 否则 -> 回到 agentic_model
//	    - 无工具调用 -> END
//
// 参数:
//   - ctx: 上下文
//   - config: Agent 构建配置（模型、工具、最大步数、ReturnDirectly 集合）
//
// 返回值:
//   - *Agent: 构建好的 Agent 实例
//   - error: 工具节点创建、图编译等任一环节失败时返回错误
func NewAgent(ctx context.Context, config *AgentConfig) (_ *Agent, err error) {
	var toolsNode *compose.AgenticToolsNode

	// 先创建 Agentic 工具节点（负责调用工具并回填工具结果）
	if toolsNode, err = compose.NewAgenticToolsNode(ctx, &config.ToolsConfig); err != nil {
		return nil, err
	}

	// 创建图，并通过 WithGenLocalState 初始化本地状态 state
	graph := compose.NewGraph[[]*schema.AgenticMessage, *schema.AgenticMessage](compose.WithGenLocalState(func(ctx context.Context) *state {
		return &state{Messages: make([]*schema.AgenticMessage, 0, config.MaxStep+1)}
	}))

	// 模型节点的 pre-handler：把本轮输入的消息累积到 state.Messages 中，并将完整历史作为模型输入，
	// 保证模型能看到整个对话上下文
	modelPreHandle := func(ctx context.Context, input []*schema.AgenticMessage, state *state) ([]*schema.AgenticMessage, error) {
		state.Messages = append(state.Messages, input...)

		modifiedInput := make([]*schema.AgenticMessage, len(state.Messages))
		copy(modifiedInput, state.Messages)

		return modifiedInput, nil
	}

	// 添加模型节点（AgenticModel 节点，使用 Agentic 消息体系）
	_ = graph.AddAgenticModelNode(nodeKeyModel, config.Model,
		compose.WithStatePreHandler(modelPreHandle),
		compose.WithNodeName("News Assistant"),
	)

	// 从 START 进入模型节点
	_ = graph.AddEdge(compose.START, nodeKeyModel)

	// 工具节点的 pre-handler：
	//   - 若输入为空（用于 interrupt 恢复的 rerun 场景），回退到最后一条消息
	//   - 否则累积消息，并判断本轮调用的工具中是否有命中"直接返回"集合的，
	//     记录其 CallID 到 state.ReturnDirectlyToolCallID
	toolsNodePreHandle := func(ctx context.Context, input *schema.AgenticMessage, state *state) (*schema.AgenticMessage, error) {
		if input == nil {
			return state.Messages[len(state.Messages)-1], nil // used for rerun interrupt resume
		}
		state.Messages = append(state.Messages, input)
		state.ReturnDirectlyToolCallID = getReturnDirectlyToolCallID(input, config.ToolReturnDirectly)
		return input, nil
	}
	_ = graph.AddAgenticToolsNode(nodeKeyTools, toolsNode,
		compose.WithStatePreHandler(toolsNodePreHandle),
		compose.WithNodeName("Tools"),
	)

	// 模型节点后的分支条件：通过流式首块判断模型是否调用了工具
	modelPostBranchCondition := func(ctx context.Context, sr *schema.StreamReader[*schema.AgenticMessage]) (endNode string, err error) {
		if isToolCall, err := firstChunkStreamToolCallChecker(ctx, sr); err != nil {
			return "", err
		} else if isToolCall {
			return nodeKeyTools, nil // 有工具调用，进入工具节点
		}
		return compose.END, nil // 无工具调用，输出最终答案
	}

	// 注册模型节点的流式分支
	_ = graph.AddBranch(nodeKeyModel, compose.NewStreamGraphBranch(modelPostBranchCondition,
		map[string]bool{
			nodeKeyTools: true,
			compose.END:  true,
		},
	))

	// 构建"直接返回"机制：命中配置的工具后，工具节点直接引向 direct_return 节点并结束
	if err = buildReturnDirectly(graph); err != nil {
		return nil, err
	}

	compileOpts := []compose.GraphCompileOption{
		compose.WithMaxRunSteps(config.MaxStep), // 限制最大步数，防止无限循环
		compose.WithNodeTriggerMode(compose.AnyPredecessor),
	}
	runnable, err := graph.Compile(ctx, compileOpts...)
	if err != nil {
		return nil, err
	}

	return &Agent{
		runnable:         runnable,
		graph:            graph,
		graphAddNodeOpts: []compose.GraphAddNodeOpt{compose.WithGraphCompileOptions(compileOpts...)},
	}, nil
}

// firstChunkStreamToolCallChecker 判断流式消息中是否包含函数工具调用。
// 只读取首个分片内的 ContentBlock 就能确定模型是否在调用工具，读取后立即关闭流。
// 参数:
//   - ctx: 上下文
//   - sr: 消息流读取器
//
// 返回值:
//   - bool: 消息流中存在函数工具调用则返回 true
//   - error: 读取消息出错时返回错误
func firstChunkStreamToolCallChecker(_ context.Context, sr *schema.StreamReader[*schema.AgenticMessage]) (bool, error) {
	defer sr.Close()

	for {
		msg, err := sr.Recv()
		if err == io.EOF {
			return false, nil // 流读完仍未发现工具调用
		}
		if err != nil {
			return false, err
		}

		// 遍历消息的所有 ContentBlock，检查是否存在函数工具调用块
		for _, block := range msg.ContentBlocks {
			if block.Type == schema.ContentBlockTypeFunctionToolCall {
				return true, nil
			}
		}
	}
}

// buildReturnDirectly 在图中构建"直接返回"分支机制。
//
// 实现要点：
//  1. 新增一个 direct_return lambda 节点：从工具节点输出的多条消息流中，
//     过滤出 CallID 与 state.ReturnDirectlyToolCallID 匹配的那条工具结果消息直接返回
//  2. 给工具节点增加分支：
//     - 若存在 ReturnDirectlyToolCallID -> 进入 direct_return -> END
//     - 否则 -> 回到模型节点继续推理
//
// 参数:
//   - graph: 要修改的目标图
//
// 返回值: error 构建分支或节点失败时返回错误
func buildReturnDirectly(graph *compose.Graph[[]*schema.AgenticMessage, *schema.AgenticMessage]) (err error) {
	// direct_return 节点：将消息流按需转换为单条消息
	directReturn := func(ctx context.Context, msgs *schema.StreamReader[[]*schema.AgenticMessage]) (*schema.StreamReader[*schema.AgenticMessage], error) {
		return schema.StreamReaderWithConvert(msgs, func(msgs []*schema.AgenticMessage) (*schema.AgenticMessage, error) {
			var msg *schema.AgenticMessage
			// 从 state 中读取本轮的 ReturnDirectlyToolCallID，找到对应的工具结果消息
			err = compose.ProcessState[*state](ctx, func(_ context.Context, state *state) error {
				for i := range msgs {
					msg_ := msgs[i]
					for _, block := range msg_.ContentBlocks {
						if block.Type == schema.ContentBlockTypeFunctionToolResult &&
							block.FunctionToolResult != nil &&
							block.FunctionToolResult.CallID == state.ReturnDirectlyToolCallID {
							msg = msg_
							return nil
						}
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			// 若未找到匹配的消息，返回 ErrNoValue 触发回退逻辑
			if msg == nil {
				return nil, schema.ErrNoValue
			}
			return msg, nil
		}), nil
	}

	nodeKeyDirectReturn := "direct_return"
	// 添加 lambda 节点作为直接返回节点
	if err = graph.AddLambdaNode(nodeKeyDirectReturn, compose.TransformableLambda(directReturn)); err != nil {
		return err
	}

	// this branch checks if the tool called should return directly. It either leads to END or back to AgenticModel
	// 给工具节点添加分支：判断本轮是否应直接返回（进入 direct_return）还是回到模型继续推理
	err = graph.AddBranch(nodeKeyTools, compose.NewStreamGraphBranch(func(ctx context.Context, msgsStream *schema.StreamReader[[]*schema.AgenticMessage]) (endNode string, err error) {
		msgsStream.Close()

		err = compose.ProcessState[*state](ctx, func(_ context.Context, state *state) error {
			if len(state.ReturnDirectlyToolCallID) > 0 {
				endNode = nodeKeyDirectReturn // 命中直接返回
			} else {
				endNode = nodeKeyModel // 否则回到模型节点继续 ReAct 循环
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		return endNode, nil
	}, map[string]bool{nodeKeyModel: true, nodeKeyDirectReturn: true}))
	if err != nil {
		return err
	}

	// 直接返回节点指向 END
	return graph.AddEdge(nodeKeyDirectReturn, compose.END)
}

// genToolInfos 根据工具节点配置，调用每个工具的 Info 生成工具描述信息列表。
// 参数:
//   - ctx: 上下文
//   - config: 工具节点配置
//
// 返回值:
//   - []*schema.ToolInfo: 所有工具的元信息列表（用于注入模型，告知其可用的工具）
//   - error: 任一工具 Info 调用失败时返回错误
func genToolInfos(ctx context.Context, config compose.ToolsNodeConfig) ([]*schema.ToolInfo, error) {
	toolInfos := make([]*schema.ToolInfo, 0, len(config.Tools))
	for _, t := range config.Tools {
		tl, err := t.Info(ctx)
		if err != nil {
			return nil, err
		}

		toolInfos = append(toolInfos, tl)
	}

	return toolInfos, nil
}

// getReturnDirectlyToolCallID 检查本轮模型消息中的函数工具调用，
// 若存在命中 toolReturnDirectly 集合的工具，则返回该调用的 CallID，否则返回空字符串。
// 参数:
//   - input: 模型输出的 Agentic 消息
//   - toolReturnDirectly: "命中即返回"的工具名集合
//
// 返回值: 命中的工具调用 CallID，未命中则返回 ""
func getReturnDirectlyToolCallID(input *schema.AgenticMessage, toolReturnDirectly map[string]struct{}) string {
	// 集合为空则直接返回空，避免无意义遍历
	if len(toolReturnDirectly) == 0 {
		return ""
	}

	// 遍历消息中的所有 ContentBlock，过滤出函数工具调用块
	for _, block := range input.ContentBlocks {
		if block.Type != schema.ContentBlockTypeFunctionToolCall {
			continue
		}
		// 命中即返回该调用的 CallID（多个命中的话取第一个）
		if _, ok := toolReturnDirectly[block.FunctionToolCall.Name]; ok {
			return block.FunctionToolCall.CallID
		}
	}

	return ""
}

// AgentOption 封装了一批 compose.Option，用于给 Agent 的调用传递底层图的选项。
type AgentOption struct {
	composeOptions []compose.Option
}

// GetComposeOptions 将多个 AgentOption 中封装的 compose.Option 展开合并。
// 参数:
//   - opts: AgentOption 列表
//
// 返回值: 合并后的 compose.Option 列表
func GetComposeOptions(opts ...AgentOption) []compose.Option {
	var result []compose.Option
	for _, opt := range opts {
		result = append(result, opt.composeOptions...)
	}

	return result
}

// WithComposeOptions 将一组 compose.Option 包装为 AgentOption。
// 参数:
//   - opts: 要包装的 compose.Option
//
// 返回值: 包装后的 AgentOption
func WithComposeOptions(opts ...compose.Option) AgentOption {
	return AgentOption{
		composeOptions: opts,
	}
}

// Generate generates a response from the agent.
// Generate 以 Invoke 方式从 Agent 获取回复。
// 参数:
//   - ctx: 上下文
//   - input: 输入的消息列表
//   - opts: Agent 调用选项
//
// 返回值:
//   - *schema.AgenticMessage: 最终回复的 Agentic 消息
//   - error: 调用失败时返回错误
func (r *Agent) Generate(ctx context.Context, input []*schema.AgenticMessage, opts ...AgentOption) (*schema.AgenticMessage, error) {
	return r.runnable.Invoke(ctx, input, GetComposeOptions(opts...)...)
}

// Stream calls the agent and returns a stream response.
// Stream 以流式方式从 Agent 获取回复。
// 参数:
//   - ctx: 上下文
//   - input: 输入的消息列表
//   - opts: Agent 调用选项
//
// 返回值:
//   - *schema.StreamReader[*schema.AgenticMessage]: 流式回复读取器
//   - error: 调用失败时返回错误
func (r *Agent) Stream(ctx context.Context, input []*schema.AgenticMessage, opts ...AgentOption) (output *schema.StreamReader[*schema.AgenticMessage], err error) {
	return r.runnable.Stream(ctx, input, GetComposeOptions(opts...)...)
}

// ExportGraph exports the underlying graph from Agent, along with the []compose.GraphAddNodeOpt to be used when adding this graph to another graph.
// ExportGraph 导出 Agent 的内部图以及将其作为子图加入其他图时所需的 GraphAddNodeOpt。
// 返回值:
//   - compose.AnyGraph: 内部图结构
//   - []compose.GraphAddNodeOpt: 添加到其他图时需要携带的选项
func (r *Agent) ExportGraph() (compose.AnyGraph, []compose.GraphAddNodeOpt) {
	return r.graph, r.graphAddNodeOpts
}
