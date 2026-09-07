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

// 本文件提供了模型调用重试相关的辅助函数。
// 用于处理 429 限流错误的自动重试配置和重试状态检测。
package helpers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/deep"
)

// ApplyMessageModelRetry 为 Agent 配置模型调用的自动重试策略。
// 最多重试 5 次，仅对 429 / Too Many Requests / qpm limit 等限流错误进行重试。
func ApplyMessageModelRetry[M adk.MessageType](cfg *deep.TypedConfig[M]) {
	cfg.ModelRetryConfig = &adk.TypedModelRetryConfig[M]{
		MaxRetries: 5,
		IsRetryAble: func(_ context.Context, err error) bool {
			return strings.Contains(err.Error(), "429") ||
				strings.Contains(err.Error(), "Too Many Requests") ||
				strings.Contains(err.Error(), "qpm limit")
		},
	}
}

// IsModelRetryInProgress 判断错误是否为正在进行的模型重试。
func IsModelRetryInProgress(err error) bool {
	var willRetry *adk.WillRetryError
	return errors.As(err, &willRetry)
}

// LogModelRetry 如果错误为模型重试错误，则将重试信息写入日志并返回 true。
func LogModelRetry(w io.Writer, err error) bool {
	if !IsModelRetryInProgress(err) {
		return false
	}
	if w != nil {
		fmt.Fprintf(w, "\n[retry] model call failed, retrying: %v\n", err)
	}
	return true
}
