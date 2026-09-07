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

// Package main（本目录为 agentic 示例）
// 本示例演示如何使用 eino 的 Agentic 能力（agenticark 模型 + 自定义 Agent 图）构建
// 一个"新闻助手"ReAct 智能体，并接入 CozeLoop 观测服务。
//
// 与常规 react.NewAgent 不同，本示例完全使用 AgenticMessage / AgenticModel 体系：
//   - 模型层：使用 agenticark（火山方舟 Responses API），并开启 ServerTool(web_search)
//   - Agent 层：在 react.go 中手写 ReAct 图（模型节点 -> 工具节点 -> 分支），
//     支持 ReturnDirectly 机制（命中指定工具后直接结束）
//   - 工具层：本文件定义 summarize_news 与 get_user_location 两个本地工具
package main

import (
	"context"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	orderedmap "github.com/wk8/go-ordered-map/v2"
)

// 本文件定义的工具名常量
const (
	summarizeNewsToolName   = "summarize_news" // 新闻摘要工具：模型把检索到的新闻整理成结构化结果
	getUserLocationToolName = "get_user_location"
)

// SummarizeNewsTool 实现"新闻整理"工具。
// 该工具的作用是让模型把解读到的新闻整理成结构化数据（日期/标题/摘要列表）再返回，
// 因此在执行阶段直接透传模型传入的参数（argumentsInJSON），不经过真实后端。
type SummarizeNewsTool struct{}

// NewsSummary 表示一条结构化的新闻摘要。
// 字段:
//   - Date:    新闻日期，格式如 2026-01-13
//   - Title:   新闻标题
//   - Summary: 新闻摘要正文，限制 100 词内
type NewsSummary struct {
	Date    string `json:"date"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// SummarizeNewsToolInput 是 summarize_news 工具的入参结构，包含一批新闻摘要。
type SummarizeNewsToolInput struct {
	News []*NewsSummary `json:"news"`
}

// Info 返回 summarize_news 工具的描述信息，使用 JSON Schema 描述参数结构。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *schema.ToolInfo: 工具元信息，要求参数为 { news: [ { date, title, summary } ] }
//   - error: 错误信息
func (s *SummarizeNewsTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	// 定义参数的 JSON Schema：顶层为对象，news 为对象数组，每个元素含 date/title/summary
	sc := &jsonschema.Schema{
		Type: "object",
		Properties: orderedmap.New[string, *jsonschema.Schema](
			orderedmap.WithInitialData[string, *jsonschema.Schema](
				orderedmap.Pair[string, *jsonschema.Schema]{
					Key: "news",
					Value: &jsonschema.Schema{
						Type: "array",
						Items: &jsonschema.Schema{
							Type: "object",
							Properties: orderedmap.New[string, *jsonschema.Schema](
								orderedmap.WithInitialData[string, *jsonschema.Schema](
									orderedmap.Pair[string, *jsonschema.Schema]{
										Key: "date",
										Value: &jsonschema.Schema{
											Type:        "string",
											Description: "The date of the news. e.g. 2026-01-13",
											Pattern:     `^\d{4}-\d{2}-\d{2}$`, // 日期格式约束
										},
									},
									orderedmap.Pair[string, *jsonschema.Schema]{
										Key: "title",
										Value: &jsonschema.Schema{
											Type:        "string",
											Description: "The title of the news.",
										},
									},
									orderedmap.Pair[string, *jsonschema.Schema]{
										Key: "summary",
										Value: &jsonschema.Schema{
											Type:        "string",
											Description: "The summary of the news. Limit to 100 words.",
										},
									},
								),
							),
							Required: []string{"time", "title", "summary"}, // 注意：Required 中的 "time" 与定义的属性字段（date/title/summary）不完全一致，仅为示例演示
						},
					},
				},
			),
		),
		Required: []string{"news"},
	}

	return &schema.ToolInfo{
		Name:        summarizeNewsToolName,
		Desc:        "Summarize the news.",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(sc), // 通过 JSON Schema 定义参数
	}, nil
}

// InvokableRun 是 summarize_news 的执行逻辑。
// 由于工具本身只是让模型输出结构化结果，这里直接将模型传入的参数原样返回。
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: JSON 格式的参数
//   - opts: 工具调用选项
//
// 返回值:
//   - string: 原样透传的参数 JSON
//   - error: 本实现不会出错
func (s *SummarizeNewsTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	return argumentsInJSON, nil
}

// GetUserLocationTool 实现"获取用户所在国家"工具。
// 工具本身是模拟实现：根据传入的语言参数返回对应的国家。
type GetUserLocationTool struct{}

// Info 返回 get_user_location 工具的描述信息。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *schema.ToolInfo: 工具元信息，参数 language 限定为 en/zh，默认 zh
//   - error: 错误信息
func (g *GetUserLocationTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: getUserLocationToolName,
		Desc: "Get the user's country",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{
			Type: "object",
			Properties: orderedmap.New[string, *jsonschema.Schema](
				orderedmap.WithInitialData[string, *jsonschema.Schema](
					orderedmap.Pair[string, *jsonschema.Schema]{
						Key: "language",
						Value: &jsonschema.Schema{
							Type:        "string",
							Description: "The language of the user using",
							Enum:        []any{"en", "zh"}, // 仅允许 en / zh 两种取值
							Default:     "zh",
						},
					},
				),
			),
			Required: []string{"language"},
		}),
	}, nil
}

// GetUserLocationToolInput 是 get_user_location 工具的入参结构。
type GetUserLocationToolInput struct {
	Language string `json:"language"` // 用户使用的语言
}

// InvokableRun 是 get_user_location 的执行逻辑，根据语言参数模拟返回用户所在国家。
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: JSON 格式参数，包含 language 字段
//   - opts: 工具调用选项
//
// 返回值:
//   - string: 国家名（en -> United States，zh -> China）
//   - error: 解析失败或语言不受支持时返回错误
func (g *GetUserLocationTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	var input GetUserLocationToolInput
	// 使用 sonic 高性能解析 JSON 参数
	if err := sonic.UnmarshalString(argumentsInJSON, &input); err != nil {
		return "", err
	}
	// 根据语言返回模拟的用户所在国家
	switch input.Language {
	case "en":
		return "United States", nil
	case "zh":
		return "China", nil
	default:
		return "", fmt.Errorf("unsupported language: %s", input.Language)
	}
}
