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

// 本文件定义了消息类型枚举（Kind）和相关辅助函数。
// chatwitheino 支持两种消息表示：Message（传统 ChatCompletion 格式）和 AgenticMessage（Responses API 格式）。
// 通过 MESSAGE_KIND 环境变量切换，默认使用 AgenticMessage。
package msgops

import (
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// Kind 标识 chatwitheino 运行使用的消息表示形式。
type Kind string

const (
	KindMessage Kind = "message"
	KindAgentic Kind = "agentic"
)

// KindFromEnv 从环境变量 MESSAGE_KIND 读取消息类型。
// 默认返回 KindAgentic，仅在显式设置 MESSAGE_KIND=message 时返回 KindMessage。
func KindFromEnv() Kind {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MESSAGE_KIND"))) {
	case string(KindAgentic), "agenticmessage", "agentic_message":
		return KindAgentic
	case string(KindMessage):
		return KindMessage
	default:
		return KindAgentic
	}
}

// KindOf 通过泛型类型参数 M 判断其对应的消息类型。
func KindOf[M adk.MessageType]() Kind {
	var zero M
	switch any(zero).(type) {
	case *schema.AgenticMessage:
		return KindAgentic
	default:
		return KindMessage
	}
}

// DefaultSessionDir 返回当前消息类型对应的默认会话存储目录。
func DefaultSessionDir(kind Kind) string {
	if kind == KindAgentic {
		if dir := strings.TrimSpace(os.Getenv("SESSION_DIR_AGENTIC")); dir != "" {
			return dir
		}
		return "./data/sessions_agentic"
	}
	if dir := strings.TrimSpace(os.Getenv("SESSION_DIR")); dir != "" {
		return dir
	}
	return "./data/sessions"
}

// ValidateKind 校验存储的会话文件是否与当前消息类型匹配。
func ValidateKind(stored, target Kind, legacyMessageOK bool) error {
	if stored == "" && target == KindMessage && legacyMessageOK {
		return nil
	}
	if stored == "" {
		return fmt.Errorf("session file has no message_kind; current MESSAGE_KIND=%s", target)
	}
	if stored != target {
		return fmt.Errorf("session file uses message_kind=%s; current MESSAGE_KIND=%s", stored, target)
	}
	return nil
}
