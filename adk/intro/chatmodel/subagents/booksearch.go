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
// 本文件定义了一个图书搜索工具（search_book）。
// 该工具允许 AI 模型基于用户偏好（如图书类型、篇幅限制、最低评分）
// 来搜索图书。工具参数结构通过 JSON Schema 描述，
// 让模型能够理解并正确填充工具参数。
//
// 主要功能：
// 1. 定义图书搜索的输入参数结构（类型、页数、评分）
// 2. 定义图书搜索的输出结构（图书列表）
// 3. 创建可调用的图书搜索工具
//
// 说明：
// 本示例中搜索逻辑被简化为返回固定的图书推荐结果，
// 实际使用时应替换为真实的图书数据库或 API 查询逻辑。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断工具

package subagents

import (
	"context"
	"log"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// BookSearchInput 定义图书搜索工具的输入参数结构。
// 该结构会被转换为 JSON Schema，供 AI 模型理解参数格式。
// 各字段通过 jsonschema_description 描述参数含义，并可使用 enum 限定可选值。
type BookSearchInput struct {
	Genre     string `json:"genre" jsonschema_description:"Preferred book genre,enum=fiction,enum=sci-fi,enum=mystery,enum=biography,enum=business"` // 用户偏好的图书类型
	MaxPages  int    `json:"max_pages" jsonschema_description:"Maximum page length (0 for no limit)"`                                                // 最大页数限制，0 表示不限制
	MinRating int    `json:"min_rating" jsonschema_description:"Minimum user rating (0-5 scale)"`                                                    // 最低用户评分（0-5 分制）
}

// BookSearchOutput 定义图书搜索工具的输出结构。
// 包含搜索到的图书列表。
type BookSearchOutput struct {
	Books []string // 搜索到的图书列表
}

// NewBookRecommender 创建并返回图书搜索工具。
//
// 功能说明：
// 使用 utils.InferTool 基于函数签名自动推断工具的参数结构，
// 创建一个名为 "search_book" 的可调用工具。
// AI 模型可以根据用户偏好调用此工具搜索图书。
//
// 参数：
//   - 无
//
// 返回值：
//   - tool.InvokableTool: 可调用的图书搜索工具
func NewBookRecommender() tool.InvokableTool {
	// 通过函数签名推断创建图书搜索工具
	bookSearchTool, err := utils.InferTool("search_book", "Search books based on user preferences",
		// 实际的图书搜索函数
		func(ctx context.Context, input *BookSearchInput) (output *BookSearchOutput, err error) {
			// 此处为图书搜索的核心逻辑
			// 在真实场景中，应在此处调用图书数据库或 API 进行搜索
			// 本示例简化为返回固定的图书推荐结果
			return &BookSearchOutput{Books: []string{"God's blessing on this wonderful world!"}}, nil
		},
	)
	if err != nil {
		// 工具创建失败时，终止程序
		log.Fatalf("failed to create search book tool: %v", err)
	}
	return bookSearchTool
}
