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

// 本示例演示了如何使用 Eino 的 MultiQuery Retriever（多查询检索器）。
// MultiQuery Retriever 会将原始查询改写为多个变体查询，然后分别执行检索，
// 最后将所有结果合并去重，提高检索的召回率和多样性。
//
// 核心流程：
//  1. 使用 RewriteHandler 将原始查询改写为多个变体查询
//  2. 对每个变体查询分别执行原始检索器
//  3. 使用 FusionFunc 合并所有检索结果（默认按文档 ID 去重）
//
// 运行前提：
//   - 设置环境变量：OPENAI_API_KEY, OPENAI_BASE_URL, OPENAI_MODEL_NAME
//   - 设置环境变量：VIKING_DB_HOST, VIKING_DB_REGION, VIKING_DB_AK, VIKING_DB_SK
package main

import (
	"context"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino-ext/components/retriever/volc_vikingdb"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/flow/retriever/multiquery"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 从环境变量读取 OpenAI 配置（用于查询改写）
	openAIAPIKey := os.Getenv("OPENAI_API_KEY")
	openAIBaseURL := os.Getenv("OPENAI_BASE_URL")
	openAIModelName := os.Getenv("OPENAI_MODEL_NAME")

	// 从环境变量读取 VikingDB 配置（用于向量检索）
	vikingDBHost := os.Getenv("VIKING_DB_HOST")
	vikingDBRegion := os.Getenv("VIKING_DB_REGION")
	vikingDBAK := os.Getenv("VIKING_DB_AK")
	vikingDBSK := os.Getenv("VIKING_DB_SK")

	ctx := context.Background()

	// 创建 VikingDB 检索器实例
	vk, err := newVikingDBRetriever(ctx, vikingDBHost, vikingDBRegion, vikingDBAK, vikingDBSK)
	if err != nil {
		logs.Errorf("newVikingDBRetriever failed, err=%v", err)
		return
	}

	// 创建 OpenAI 聊天模型实例（用于查询改写）
	llm, err := newChatModel(ctx, openAIBaseURL, openAIAPIKey, openAIModelName)
	if err != nil {
		logs.Errorf("newChatModel failed, err=%v", err)
		return
	}

	// 创建 MultiQuery 检索器
	// Config 配置说明：
	//   - RewriteHandler：查询改写函数，将原始查询改写为多个变体
	//   - MaxQueriesNum：最大改写查询数量，限制改写后的查询数
	//   - OrigRetriever：原始检索器，用于执行每个变体查询的检索
	//   - FusionFunc：结果融合函数，nil 表示使用默认的去重合并策略
	mqr, err := multiquery.NewRetriever(ctx, &multiquery.Config{
		// 使用 LLM 进行查询改写
		// 提示词要求模型生成 3 个改写后的搜索查询，每行一个
		RewriteHandler: func(ctx context.Context, query string) ([]string, error) {
			// 调用 LLM 生成改写后的查询
			out, err := llm.Generate(ctx, []*schema.Message{
				schema.SystemMessage("Generate 3 rewritten search queries, one per line. Output plain text only."),
				schema.UserMessage(query),
			})
			if err != nil {
				return nil, err
			}
			if out == nil {
				return nil, nil
			}
			// 按换行符分割改写后的查询，并过滤空行
			parts := strings.Split(out.Content, "\n")
			queries := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				queries = append(queries, p)
			}
			return queries, nil
		},
		MaxQueriesNum: 3,   // 最多生成 3 个改写查询
		OrigRetriever: vk,  // 使用 VikingDB 作为底层检索器
		FusionFunc:    nil, // 使用默认融合策略（按文档 ID 去重）
	})
	if err != nil {
		logs.Errorf("NewMultiQueryRetriever failed, err=%v", err)
		return
	}

	// 执行多查询检索
	// 流程：原始查询 -> LLM 改写为 3 个变体 -> 分别检索 -> 融合结果
	resp, err := mqr.Retrieve(ctx, "tourist attraction")
	if err != nil {
		logs.Errorf("Multi-Query Retrieve failed, err=%v", err)
		return
	}

	logs.Infof("Multi-Query Retrieve success, docs=%v", resp)

	// 第二种方式：使用自定义的查询改写逻辑（不依赖 LLM）
	// 直接按换行符分割原始查询作为多个变体
	mqr, err = multiquery.NewRetriever(ctx, &multiquery.Config{
		// 简单的查询改写：按换行符分割原始查询
		RewriteHandler: func(ctx context.Context, query string) ([]string, error) {
			return strings.Split(query, "\n"), nil
		},
		MaxQueriesNum: 3,
		OrigRetriever: vk,
		FusionFunc:    nil,
	})
	if err != nil {
		logs.Errorf("NewMultiQueryRetriever failed, err=%v", err)
		return
	}

	// 使用自定义改写逻辑执行检索
	resp, err = mqr.Retrieve(ctx, "tourist attraction")
	if err != nil {
		logs.Errorf("Multi-Query Retrieve failed, err=%v", err)
		return
	}

	logs.Infof("Multi-Query Retrieve success, docs=%v", resp)
}

// newChatModel 创建一个 OpenAI 聊天模型实例，用于查询改写。
// 参数：
//   - ctx：上下文对象
//   - baseURL：OpenAI API 基础 URL
//   - apiKey：OpenAI API 密钥
//   - modelName：模型名称
//
// 返回值：
//   - model.ToolCallingChatModel：支持工具调用的聊天模型实例
//   - err：错误信息
func newChatModel(ctx context.Context, baseURL, apiKey, modelName string) (model.ToolCallingChatModel, error) {
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   modelName,
	})
}

// newVikingDBRetriever 创建一个基于 VikingDB 的检索器实例。
// VikingDB 是火山引擎的向量数据库，支持语义检索。
// 参数：
//   - ctx：上下文对象
//   - host：VikingDB 服务地址
//   - region：VikingDB 服务区域
//   - ak：访问密钥（Access Key）
//   - sk：访问密钥（Secret Key）
//
// 返回值：
//   - retriever.Retriever：检索器实例
//   - err：错误信息
func newVikingDBRetriever(ctx context.Context, host, region, ak, sk string) (retriever.Retriever, error) {
	baseTopK := 5 // 返回最相似的 5 个结果
	return volc_vikingdb.NewRetriever(ctx, &volc_vikingdb.RetrieverConfig{
		Host:   host,
		Region: region,
		AK:     ak,
		SK:     sk,
		EmbeddingConfig: volc_vikingdb.EmbeddingConfig{
			UseBuiltin: true, // 使用内置的 Embedding 模型
		},
		Index: "3", // 索引版本号，需要根据实际情况替换
		TopK:  &baseTopK,
	})
}
