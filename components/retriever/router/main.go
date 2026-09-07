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
 * distributed under the distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// 本示例演示了如何使用 Eino 的 Retriever Router（检索路由器）。
// Router 可以根据查询内容动态选择一个或多个检索器进行检索，
// 并将多个检索器的结果通过融合函数（FusionFunc）合并。
//
// 核心功能：
//   - 根据查询内容动态路由到不同的检索器
//   - 支持同时调用多个检索器
//   - 使用 RRF（Reciprocal Rank Fusion）等融合算法合并结果
//
// 运行前提：
//   - 设置环境变量：VIKING_DB_HOST, VIKING_DB_REGION, VIKING_DB_AK, VIKING_DB_SK
package main

import (
	"context"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/retriever/volc_vikingdb"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/flow/retriever/router"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 从环境变量读取 VikingDB 配置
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

	// 创建检索路由器
	// Config 配置说明：
	//   - Retrievers：注册多个检索器，以名称为键（"1"、"2"、"3"）
	//   - Router：路由函数，根据查询内容决定调用哪些检索器
	//   - FusionFunc：结果融合函数，nil 表示使用默认的 RRF（Reciprocal Rank Fusion）算法
	mqr, err := router.NewRetriever(ctx, &router.Config{
		Retrievers: map[string]retriever.Retriever{
			"1": vk, // 检索器 1
			"2": vk, // 检索器 2
			"3": vk, // 检索器 3
		},
		// 路由函数：根据查询内容中包含的数字选择对应的检索器
		// 例如：查询 "tourist attraction 1" 会路由到检索器 "1"
		Router: func(ctx context.Context, query string) ([]string, error) {
			var ret []string
			if strings.Contains(query, "1") {
				ret = append(ret, "1")
			}
			if strings.Contains(query, "2") {
				ret = append(ret, "2")
			}
			if strings.Contains(query, "3") {
				ret = append(ret, "3")
			}
			return ret, nil
		},
		FusionFunc: nil, // 使用默认的 RRF 融合算法合并多个检索器的结果
	})
	if err != nil {
		logs.Errorf("NewMultiQueryRetriever failed, err=%v", err)
		return
	}

	// 执行检索调用
	// 路由器会根据查询内容选择检索器，执行检索，然后融合结果
	resp, err := mqr.Retrieve(ctx, "tourist attraction")
	if err != nil {
		logs.Errorf("Multi-Query Retrieve failed, err=%v", err)
		return
	}

	logs.Infof("Router Retrieve success, docs=%v", resp)
}

// newVikingDBRetriever 创建一个基于 VikingDB 的检索器实例。
// VikingDB 是火山引擎的向量数据库，支持语义检索。
// 使用内置的 Embedding 模型将查询文本转换为向量，然后进行相似度检索。
//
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
