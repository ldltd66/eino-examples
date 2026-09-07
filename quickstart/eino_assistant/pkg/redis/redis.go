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

// 本包封装 Redis 连接与向量索引初始化能力，
// 供知识索引与 Agent 检索共用同一套索引定义。
package redis

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/redis/go-redis/v9"
)

const (
	// RedisPrefix 是文档在 Redis 中键的前缀。
	RedisPrefix = "eino:doc:"
	// IndexName 是向量索引的名称。
	IndexName = "vector_index"

	// ContentField 文档内容字段名。
	ContentField = "content"
	// MetadataField 文档元数据字段名。
	MetadataField = "metadata"
	// VectorField 文档向量字段名。
	VectorField = "content_vector"
	// DistanceField 检索距离字段名。
	DistanceField = "distance"
)

var initOnce sync.Once

// Init 以默认参数（localhost:6379，维度 2048）初始化 Redis 向量索引，全局只执行一次。
func Init() error {
	var err error
	initOnce.Do(func() {
		err = InitRedisIndex(context.Background(), &Config{
			RedisAddr: "localhost:6379",
			Dimension: 2048,
		})
	})
	return err
}

// Config 配置 Redis 地址与向量维度。
type Config struct {
	RedisAddr string
	Dimension int
}

// InitRedisIndex 确保 Redis 向量索引存在：先检查 FT.INFO，
// 索引不存在时用 FT.CREATE 创建（HASH 结构、FLAT 向量、COSINE 度量），
// 创建后再次验证，保证后续写入与检索可用。
func InitRedisIndex(ctx context.Context, config *Config) (err error) {
	if config.Dimension <= 0 {
		return fmt.Errorf("dimension must be positive")
	}

	client := redis.NewClient(&redis.Options{
		Addr:     config.RedisAddr,
		Protocol: 2,
	})

	defer func() {
		if err != nil {
			client.Close()
		}
	}()

	if err = client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("failed to connect to Redis: %w", err)
	}

	indexName := fmt.Sprintf("%s%s", RedisPrefix, IndexName)

	// 检查是否存在索引
	exists, err := client.Do(ctx, "FT.INFO", indexName).Result()
	if err != nil {
		if !strings.Contains(err.Error(), "Unknown index name") {
			return fmt.Errorf("failed to check if index exists: %w", err)
		}
		err = nil
	} else if exists != nil {
		return nil
	}

	// 创建新索引
	createIndexArgs := []interface{}{
		"FT.CREATE", indexName,
		"ON", "HASH",
		"PREFIX", "1", RedisPrefix,
		"SCHEMA",
		ContentField, "TEXT",
		MetadataField, "TEXT",
		VectorField, "VECTOR", "FLAT",
		"6",
		"TYPE", "FLOAT32",
		"DIM", config.Dimension,
		"DISTANCE_METRIC", "COSINE",
	}

	if err = client.Do(ctx, createIndexArgs...).Err(); err != nil {
		return fmt.Errorf("failed to create index: %w", err)
	}

	// 验证索引是否创建成功
	if _, err = client.Do(ctx, "FT.INFO", indexName).Result(); err != nil {
		return fmt.Errorf("failed to verify index creation: %w", err)
	}

	return nil
}
