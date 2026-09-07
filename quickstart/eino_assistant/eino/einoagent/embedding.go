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

package einoagent

import (
	"context"
	"os"

	"github.com/cloudwego/eino-ext/components/embedding/ark"
	"github.com/cloudwego/eino/components/embedding"
)

// newEmbedding 创建文本向量化组件。
// 使用火山方舟（ARK）的多模态 Embedding 接口，模型名称与 API Key 从环境变量读取。
func newEmbedding(ctx context.Context) (eb embedding.Embedder, err error) {
	// TODO 在此修改组件配置。
	apiType := ark.APITypeMultiModal
	config := &ark.EmbeddingConfig{
		BaseURL: "https://ark.cn-beijing.volces.com/api/v3",
		Model:   os.Getenv("ARK_EMBEDDING_MODEL"),
		APIKey:  os.Getenv("ARK_API_KEY"),
		APIType: &apiType,
	}
	eb, err = ark.NewEmbedder(ctx, config)
	if err != nil {
		return nil, err
	}
	return eb, nil
}
