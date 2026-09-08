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
// 本文件实现"审查代理（ReviewAgent）"——一个自定义 Agent，用于人工反馈循环：
// 1. Run：从会话中读取写作子代理的产出（content_to_review），触发一个携带
//    FeedbackInfo 的状态化中断（StatefulInterrupt），暂停等用户输入反馈；
// 2. Resume：
//    - 若恢复目标不是本代理（info.IsResumeTarget 为 false），以同样的审查内容再次中断；
//    - 校验恢复数据（期待 *FeedbackInfo）；
//    - NoNeedToEdit 为 true：发送 ExitAction 结束整个循环；
//    - 否则把用户反馈作为 Assistant 消息发送给迭代器，FeedbackInfo 会被写作子代理接续处理。
//
// 注册：init() 中通过 schema.Register 注册 FeedbackInfo 类型，保证检查点 gob 序列化正确。
//
// 依赖关系：
// - github.com/cloudwego/eino/adk: eino ADK 核心包（Agent 接口、事件/中断 API、会话值）
// - github.com/cloudwego/eino/schema: 消息与类型注册
package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// init 在包初始化时注册 FeedbackInfo 类型，
// 使 gob 在检查点序列化/反序列化时能正确处理该类型。
func init() {
	// Register the FeedbackInfo type so that gob can correctly handle it during serialization.
	schema.Register[*FeedbackInfo]()
}

// ReviewAgent 是"审查代理"，实现 adk.Agent 接口（Name / Description / Run / Resume），
// 通过中断-恢复机制把写作成果交给人工审查。
type ReviewAgent struct {
	AgentName string // 代理名称
	AgentDesc string // 代理描述
}

// Name 返回代理名称。
func (r ReviewAgent) Name(ctx context.Context) string {
	return r.AgentName
}

// Description 返回代理描述。
func (r ReviewAgent) Description(ctx context.Context) string {
	return r.AgentDesc
}

// FeedbackInfo 定义审查循环用的中断信息：
// 包含写作子代理的原始产出、用户的反馈文本，以及是否无需修改。
type FeedbackInfo struct {
	OriginalContent string  // 需要审查的原始内容
	Feedback        *string // 用户的修改反馈
	NoNeedToEdit    bool    // 内容无需修改
}

// String 把审查请求格式化为向用户展示的文本。
func (fi *FeedbackInfo) String() string {
	return fmt.Sprintf("Original content to review: \n`\n%s\n`. \n\nIf you think the content is good as it is, please reply with \"No need to edit\". \nOtherwise, please provide your feedback.", fi.OriginalContent)
}

// Run 是审查代理的首次执行入口：
// 从会话中读取待审查内容，若缺失则返回错误事件；
// 否则构造 FeedbackInfo 并触发一个状态化中断（携带原内容作为中断状态），暂停等待用户反馈。
//
// 参数：
//   - ctx: 上下文
//   - input: 代理输入
//   - options: 运行选项
//
// 返回值：
//   - *adk.AsyncIterator[*adk.AgentEvent]: 事件迭代器（此处仅触发中断）
func (r ReviewAgent) Run(ctx context.Context, input *adk.AgentInput,
	options ...adk.AgentRunOption,
) *adk.AsyncIterator[*adk.AgentEvent] {
	iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()

	go func() {
		defer gen.Close()

		// 从会话中读取写作子代理的产出
		contentToReview, ok := adk.GetSessionValue(ctx, "content_to_review")
		if !ok {
			event := &adk.AgentEvent{
				Err: errors.New("content_to_review not found in session"),
			}
			gen.Send(event)
			return
		}

		// 构造审查信息并触发状态化中断（中断状态保存原始内容）
		feInfo := &FeedbackInfo{
			OriginalContent: contentToReview.(string),
		}

		event := adk.StatefulInterrupt(ctx, feInfo, contentToReview.(string))
		gen.Send(event)
	}()

	return iter
}

// Resume 是审查代理的恢复执行入口：
// 处理用户在中断后返回的反馈，并决定下一步动作。
//
// 分支逻辑：
// - !info.IsResumeTarget：恢复目标不是本代理，用相同内容再次触发中断；
// - info.ResumeData == nil：数据缺失，返回错误；
// - 类型断言失败：返回错误；
// - NoNeedToEdit：发送 ExitAction 结束对话；
// - Feedback == nil：反馈缺失，返回错误；
// - 其余情况：把用户反馈作为 Assistant 消息输出，交给写作子代理继续修改。
//
// 参数：
//   - ctx: 上下文
//   - info: 恢复信息（含是否为本代理目标、中断状态、恢复数据）
//   - opts: 运行选项
//
// 返回值：
//   - *adk.AsyncIterator[*adk.AgentEvent]: 事件迭代器
func (r ReviewAgent) Resume(ctx context.Context, info *adk.ResumeInfo,
	opts ...adk.AgentRunOption,
) *adk.AsyncIterator[*adk.AgentEvent] {
	iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()

	go func() {
		defer gen.Close()
		if !info.IsResumeTarget { // 恢复目标不是本代理：用同样的审查内容再次中断
			event := adk.Interrupt(ctx, &FeedbackInfo{
				OriginalContent: info.InterruptState.(string),
			})
			gen.Send(event)
			return
		}

		if info.ResumeData == nil {
			event := &adk.AgentEvent{
				Err: errors.New("review agent receives nil resume data"),
			}
			gen.Send(event)
			return
		}

		// 校验恢复数据类型
		feInfo, ok := info.ResumeData.(*FeedbackInfo)
		if !ok {
			event := &adk.AgentEvent{
				Err: errors.New("review agent receives invalid resume data"),
			}
			gen.Send(event)
			return
		}

		// 用户确认无需修改：结束整个循环
		if feInfo.NoNeedToEdit {
			event := &adk.AgentEvent{
				Action: adk.NewExitAction(),
			}
			gen.Send(event)
			return
		}

		if feInfo.Feedback == nil {
			event := &adk.AgentEvent{
				Err: errors.New("feedback is nil"),
			}
			gen.Send(event)
			return
		}

		// 输出用户反馈作为 Assistant 消息，写作子代理将据此修改作品
		event := &adk.AgentEvent{
			Output: &adk.AgentOutput{
				MessageOutput: &adk.MessageVariant{
					IsStreaming: false,
					Message: &schema.Message{
						Role:    schema.Assistant,
						Content: *feInfo.Feedback,
					},
				},
			},
		}
		gen.Send(event)
	}()

	return iter
}
