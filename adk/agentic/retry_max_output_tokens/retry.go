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
// 本文件实现"基于 max_output_tokens 递增重试"的核心逻辑：
//  1. responseInspector：从 AgenticMessage 中提取 Responses API 的 status 与 reason；
//  2. newMaxOutputTokenRetryConfig：构造 TypedModelRetryConfig，当输出因 token 上限而不完整时，
//     按 retryMaxTokens 序列逐级调高 max_output_tokens 重新调用模型；
//     全部预算用尽仍不完整时，把最后一次响应改写为清晰的中文错误提示。
//  3. openAIStatusAndReason / arkStatusAndReason：分别解析 OpenAI 与 ARK 的响应元数据；
//  4. isMaxOutputTokensIncomplete / isTokenLimitReason：判断是否属于"token 用尽导致不完整"。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/model/agenticark: ARK 的扩展元数据类型
// - github.com/cloudwego/eino/adk: eino ADK 核心包（TypedModelRetryConfig 等）
// - github.com/cloudwego/eino/components/model: 模型选项（WithMaxTokens）
// - github.com/cloudwego/eino/schema: 消息结构（AgenticMessage）
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino/adk"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// responseInspector 是响应检查器的类型别名：输入一条 AgenticMessage 输出消息，
// 返回其中的状态（status）与原因（reason）。
type responseInspector func(*schema.AgenticMessage) (status, reason string)

// newMaxOutputTokenRetryConfig 构造代理的模型重试配置，
// 用于在"输出因 max_output_tokens 用尽而不完整"时自动扩大 token 预算重新生成。
//
// 重试逻辑：
// 1. 最大重试次数 = len(retryMaxTokens)；
// 2. ShouldRetry 判断：出错或输出并非因 token 上限导致不完整时放弃重试；
// 3. 按重试序号从 retryMaxTokens 中取下一档 token 预算：
//   - 还有余量：返回 Retry 决策，携带 einoModel.WithMaxTokens(下一档），退避 100ms；
//   - 全部用尽：返回 RewriteError，把最终输出改写为清晰错误（说明已重试 N 次仍不完整）。
//
// 注意：AdditionalOptions 会在多次重试间累积，而 WithMaxTokens 是"后者生效"，
// 因此最终起作用的总是最新的 max_output_tokens 值。
//
// 参数：
//   - retryMaxTokens: 逐级递增的 token 预算序列
//   - inspect: 用于解析 status/reason 的响应检查器
//
// 返回值：
//   - *adk.TypedModelRetryConfig[*schema.AgenticMessage]: 类型化模型重试配置
func newMaxOutputTokenRetryConfig(retryMaxTokens []int, inspect responseInspector) *adk.TypedModelRetryConfig[*schema.AgenticMessage] {
	return &adk.TypedModelRetryConfig[*schema.AgenticMessage]{
		MaxRetries: len(retryMaxTokens), // 尝试次数与预算档位数一致
		ShouldRetry: func(_ context.Context, retryCtx *adk.TypedRetryContext[*schema.AgenticMessage]) *adk.TypedRetryDecision[*schema.AgenticMessage] {
			// 出错或不属于 token 上限导致的不完整时，不再重试
			if retryCtx.Err != nil || !isMaxOutputTokensIncomplete(retryCtx.OutputMessage, inspect) {
				return nil
			}

			status, reason := inspect(retryCtx.OutputMessage)
			idx := retryCtx.RetryAttempt - 1 // 本次尝试对应的预算下标
			// ShouldRetry 在每次尝试后（包括最后一次重试）都会被调用；
			// 一旦所有预算档都用完，就把输出改写为清晰错误。
			if idx >= len(retryMaxTokens) {
				return &adk.TypedRetryDecision[*schema.AgenticMessage]{
					RewriteError: fmt.Errorf("response remained incomplete after %d retries: status=%q reason=%q", len(retryMaxTokens), status, reason),
				}
			}

			// 取下一档 token 预算
			nextMaxTokens := retryMaxTokens[idx]
			fmt.Printf("[retry] attempt=%d rejected status=%q reason=%q -> max_output_tokens=%d\n",
				retryCtx.RetryAttempt, status, reason, nextMaxTokens)

			// AdditionalOptions 会在重试间累积，而 WithMaxTokens 是"后者生效"，
			// 因此只有最新的 max_output_tokens 会作用于下一次尝试。
			return &adk.TypedRetryDecision[*schema.AgenticMessage]{
				Retry:             true,
				AdditionalOptions: []einoModel.Option{einoModel.WithMaxTokens(nextMaxTokens)},
				Backoff:           100 * time.Millisecond, // 短暂退避后重试
				RejectReason:      fmt.Sprintf("response incomplete because %s; retrying with max_output_tokens=%d", reason, nextMaxTokens),
			}
		},
	}
}

// openAIStatusAndReason 从 AgenticMessage 中解析 OpenAI Responses API 的状态与不完整原因。
// 读取 ResponseMeta.OpenAIExtension；无 IncompleteDetails 时 reason 为空。
//
// 参数：
//   - msg: 输出消息
//
// 返回值：
//   - status: 响应状态
//   - reason: 不完整原因
func openAIStatusAndReason(msg *schema.AgenticMessage) (string, string) {
	if msg == nil || msg.ResponseMeta == nil || msg.ResponseMeta.OpenAIExtension == nil {
		return "", ""
	}
	ext := msg.ResponseMeta.OpenAIExtension
	if ext.IncompleteDetails == nil {
		return string(ext.Status), ""
	}
	return string(ext.Status), ext.IncompleteDetails.Reason
}

// arkStatusAndReason 从 AgenticMessage 中解析火山引擎 ARK 的状态与不完整原因。
// 支持 *agenticark.ResponseMetaExtension 与 agenticark.ResponseMetaExtension 两种形态。
//
// 参数：
//   - msg: 输出消息
//
// 返回值：
//   - status: 响应状态
//   - reason: 不完整原因
func arkStatusAndReason(msg *schema.AgenticMessage) (string, string) {
	if msg == nil || msg.ResponseMeta == nil || msg.ResponseMeta.Extension == nil {
		return "", ""
	}

	switch ext := msg.ResponseMeta.Extension.(type) {
	case *agenticark.ResponseMetaExtension:
		if ext.IncompleteDetails == nil {
			return string(ext.Status), ""
		}
		return string(ext.Status), ext.IncompleteDetails.Reason
	case agenticark.ResponseMetaExtension:
		if ext.IncompleteDetails == nil {
			return string(ext.Status), ""
		}
		return string(ext.Status), ext.IncompleteDetails.Reason
	default:
		return "", ""
	}
}

// isMaxOutputTokensIncomplete 判断输出是否"因 token 上限而不完整"：
// 状态必须为 incomplete，且原因属于 token 上限类。
//
// 参数：
//   - msg: 输出消息
//   - inspect: 响应检查器
//
// 返回值：
//   - bool: 是否属于 token 上限导致的不完整
func isMaxOutputTokensIncomplete(msg *schema.AgenticMessage, inspect responseInspector) bool {
	status, reason := inspect(msg)
	return strings.EqualFold(strings.TrimSpace(status), "incomplete") && isTokenLimitReason(reason)
}

// isTokenLimitReason 判断原因字符串是否属于 token 上限类。
//
// 参数：
//   - reason: 响应中的不完整原因
//
// 返回值：
//   - bool: 是否为 token 上限原因
func isTokenLimitReason(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case tokenLimitReason, "max_tokens", "length":
		return true
	default:
		return false
	}
}
