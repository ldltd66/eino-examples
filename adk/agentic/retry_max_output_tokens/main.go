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

// 文件功能说明：
// 本文件是"输出 token 预算自动重试"示例的程序入口，演示以下机制：
// 1. 初始以很小的 max_output_tokens（128）运行旅行规划模型，故意让输出被截断；
// 2. 模型返回 Responses API 的 incomplete 状态（原因是 max_output_tokens）；
// 3. 代理的 ModelRetryConfig（见 retry.go）自动按 4096 -> 8192 -> 16384 逐级提高 token 预算重试；
// 4. 重试事件（WillRetryError）由 printRetryEvent 捕获并打印，供观察重试过程；
// 5. 最终获得完整的中文旅行路线输出。
//
// 支持的模型提供方（环境变量 AGENTIC_MODEL_PROVIDER，缺省 openai）：
// - openai：OpenAI Responses API（需要 OPENAI_API_KEY、OPENAI_MODEL_ID，可选 OPENAI_BASE_URL）
// - ark：火山引擎 ARK（需要 ARK_API_KEY、ARK_MODEL_ID，可选 ARK_BASE_URL、ARK_MODEL_ID）
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/agenticark: ARK AgenticModel
// - github.com/cloudwego/eino-ext/components/model/agenticopenai: OpenAI AgenticModel
// - github.com/cloudwego/eino/adk: eino ADK 核心包（TypedRunner、WillRetryError）
// - github.com/cloudwego/eino/components/model: 模型接口与选项
// - github.com/cloudwego/eino/schema: 消息结构（AgenticMessage）
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino-ext/components/model/agenticopenai"
	"github.com/cloudwego/eino/adk"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	openaiResponses "github.com/openai/openai-go/v3/responses"
	arkResponses "github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses"
)

const (
	providerArk    = "ark"    // 火山引擎 ARK 提供方标识
	providerOpenAI = "openai" // OpenAI 提供方标识

	travelRouteToolName = "travel_route"      // 本地旅行路线工具名
	tokenLimitReason    = "max_output_tokens" // Responses API 中表示"输出 token 用尽"的 reason

	defaultRequestTimeout = 3 * time.Minute // 整体运行超时
)

// retryMaxTokens 定义了逐级递增的 token 预算序列，用于重试时扩大输出上限。
var retryMaxTokens = []int{4096, 8192, 16384}

// main 函数是程序入口点，驱动整个"重试扩大输出 token"流程。
func main() {
	log.SetFlags(0) // 关闭日志时间戳，保持输出干净

	provider := selectedProvider()
	initialMaxTokens := 128 // 故意设得很小，以触发输出截断

	// 整体运行超时控制
	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()

	// 创建 AgenticModel，并取得对应的响应检查器（用于解析 status/reason）
	agenticModel, inspect, modelID, err := newAgenticModel(ctx, provider)
	if err != nil {
		log.Fatal(err)
	}

	// 构建旅行规划代理（内部注册了按 token 预算递增的重试配置）
	agent, err := newTravelAgent(ctx, agenticModel, inspect)
	if err != nil {
		log.Fatal(err)
	}

	printRunHeader(provider, modelID, initialMaxTokens)

	// 创建类型化 Runner
	runner := adk.NewTypedRunner[*schema.AgenticMessage](adk.TypedRunnerConfig[*schema.AgenticMessage]{
		Agent: agent,
	})

	// 打印用户输入
	messageIndex := 1
	input := schema.UserAgenticMessage(userPrompt())
	printAgenticMessage(messageIndex, input)

	// 初始运行选项：极小的 max_output_tokens；OpenAI 还开启 store（保存会话）
	opts := []einoModel.Option{einoModel.WithMaxTokens(initialMaxTokens)}
	if provider == providerOpenAI {
		opts = append(opts, agenticopenai.WithStore(true))
	}

	// 运行代理
	iter := runner.Run(ctx,
		[]*schema.AgenticMessage{input},
		adk.WithChatModelOptions(opts),
	)

	// 消费事件：重试事件单独打印，其余打印模型输出
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if handled := printRetryEvent(event.Err); handled {
			continue // 是重试事件，已打印，跳过；用 continue 退出当前循环体
		}
		if event.Err != nil {
			log.Fatalf("agent event error: %v", event.Err)
		}

		// 从事件中提取 AgenticMessage
		msg, _, err := adk.TypedGetMessage(event)
		if err != nil {
			log.Fatalf("read agent output: %v", err)
		}
		if shouldPrintAgenticMessage(msg) {
			messageIndex++
			printAgenticMessage(messageIndex, msg)
		}
	}
}

// printRetryEvent 尝试把错误断言为 *adk.WillRetryError（表示将要重试的事件），
// 若是则打印重试信息并返回 true；否则返回 false。
//
// 参数：
//   - err: 事件携带的错误
//
// 返回值：
//   - bool: 是否是一个已打印的重试事件
func printRetryEvent(err error) bool {
	var willRetry *adk.WillRetryError
	if !errors.As(err, &willRetry) {
		return false
	}
	fmt.Printf("[retry-event] attempt=%d reason=%v\n", willRetry.RetryAttempt, willRetry.RejectReason())
	return true
}

// newAgenticModel 根据提供方创建对应的 AgenticModel 实例，并返回其响应检查器与模型 ID。
//
// 参数：
//   - ctx: 上下文
//   - provider: 提供方标识（ark / openai）
//
// 返回值：
//   - einoModel.AgenticModel: AgenticModel 实例
//   - responseInspector: 解析 AgenticMessage 中 status/reason 的检查器
//   - string: 模型 ID
//   - error: 环境变量缺失或创建失败时的错误
func newAgenticModel(ctx context.Context, provider string) (einoModel.AgenticModel, responseInspector, string, error) {
	switch provider {
	case providerArk:
		// ARK：需要 ARK_MODEL_ID（必填），APIKey/BaseURL 直接从环境变量读取
		modelID, err := requiredEnv("ARK_MODEL_ID")
		if err != nil {
			return nil, nil, "", err
		}
		enablePassBackReasoning := false // 禁用推理内容回传
		m, err := agenticark.New(ctx, &agenticark.Config{
			APIKey:                  os.Getenv("ARK_API_KEY"),
			Model:                   modelID,
			BaseURL:                 os.Getenv("ARK_BASE_URL"),
			Reasoning:               &arkResponses.ResponsesReasoning{Effort: arkResponses.ReasoningEffort_medium},
			EnablePassBackReasoning: &enablePassBackReasoning,
		})
		return m, arkStatusAndReason, modelID, err
	case providerOpenAI:
		// OpenAI：需要 OPENAI_API_KEY 与 OPENAI_MODEL_ID（必填）
		apiKey, err := requiredEnv("OPENAI_API_KEY")
		if err != nil {
			return nil, nil, "", err
		}
		modelID, err := requiredEnv("OPENAI_MODEL_ID")
		if err != nil {
			return nil, nil, "", err
		}
		timeout := defaultRequestTimeout
		m, err := agenticopenai.New(ctx, &agenticopenai.Config{
			APIKey:  apiKey,
			Model:   modelID,
			BaseURL: os.Getenv("OPENAI_BASE_URL"),
			Timeout: &timeout,
			// 额外包含 web_search 动作来源与加密推理内容
			Include: []openaiResponses.ResponseIncludable{
				openaiResponses.ResponseIncludableWebSearchCallActionSources,
				openaiResponses.ResponseIncludableReasoningEncryptedContent,
			},
		})
		return m, openAIStatusAndReason, modelID, err
	default:
		return nil, nil, "", fmt.Errorf("unsupported AGENTIC_MODEL_PROVIDER %q, expected %q or %q",
			provider, providerOpenAI, providerArk)
	}
}

// selectedProvider 读取环境变量 AGENTIC_MODEL_PROVIDER 返回其小写归一化值，
// 未设置时默认返回 "openai"。
//
// 返回值：
//   - string: 选中的模型提供方标识
func selectedProvider() string {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("AGENTIC_MODEL_PROVIDER")))
	if provider == "" {
		return providerOpenAI // 缺省使用 OpenAI
	}
	return provider
}

// requiredEnv 读取指定的必填环境变量，去掉首尾空白；为空时返回错误。
//
// 参数：
//   - name: 环境变量名
//
// 返回值：
//   - string: 环境变量值
//   - error: 未设置时返回错误
func requiredEnv(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

// printRunHeader 打印运行参数头：提供方、模型 ID、初始与重试的 token 预算。
func printRunHeader(provider, modelID string, initialMaxTokens int) {
	fmt.Printf("provider=%s model=%s initial_max_output_tokens=%d retry_max_output_tokens=%v\n",
		provider, modelID, initialMaxTokens, retryMaxTokens)
}

// printAgenticMessage 以带编号的格式打印一条 AgenticMessage。
func printAgenticMessage(index int, msg *schema.AgenticMessage) {
	if msg == nil {
		return
	}
	fmt.Printf("\n--- AgenticMessage #%d ---\n", index)
	fmt.Print(msg.String())
}

// shouldPrintAgenticMessage 判断一条消息是否需要打印：
// 若消息全部由工具调用结果内容块组成则跳过（工具结果不打印），
// 否则（含文本/工具调用块，或内容块为空）需要打印。
//
// 参数：
//   - msg: 待判断的消息
//
// 返回值：
//   - bool: 是否应该打印该消息
func shouldPrintAgenticMessage(msg *schema.AgenticMessage) bool {
	if msg == nil {
		return false
	}
	for _, block := range msg.ContentBlocks {
		if block == nil {
			continue
		}
		if block.Type != schema.ContentBlockTypeFunctionToolResult {
			return true // 存在非工具结果块（如文本/工具调用），需要打印
		}
	}
	return len(msg.ContentBlocks) == 0
}

// userPrompt 返回用户的初始请求：
// 为首次去杭州的情侣规划 3 天 2 晚旅游路线，先调用本地工具再输出结构化中文路线。
//
// 返回值：
//   - string: 用户请求文本
func userPrompt() string {
	return strings.TrimSpace(`
请为第一次去杭州的情侣规划一个 3 天 2 晚旅游路线。
请先调用本地旅游路线工具，然后输出一份中文路线，包含：每日安排、交通建议、餐饮建议、预算范围、注意事项。
`)
}
