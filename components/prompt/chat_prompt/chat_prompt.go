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

// 本示例演示了如何使用 Eino 的 ChatPrompt 组件来构建和格式化聊天消息模板。
// ChatPrompt 允许开发者定义包含占位符的消息模板，然后在运行时用具体值替换占位符，
// 生成完整的聊天消息列表供模型使用。
//
// 核心功能：
//   - 使用 FString 格式（{variable_name}）定义消息模板中的占位符
//   - 支持 SystemMessage、UserMessage、AssistantMessage 等多种消息类型
//   - 使用 MessagesPlaceholder 插入动态数量的历史消息
//   - 通过 Format 方法将模板与具体值结合，生成最终的消息列表
package main

import (
	"context"

	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/internal/logs"
)

func main() {
	// 定义系统提示词模板，包含多个 FString 格式的占位符
	// 占位符使用 {variable_name} 语法，在 Format 时会被实际值替换
	systemTpl := `你是情绪助手，你的任务是根据用户的输入，生成一段赞美的话，语句优美，韵律强。
用户姓名：{user_name}
用户年龄：{user_age}
用户性别：{user_gender}
用户喜好：{user_hobby}`

	// 使用 prompt.FromMessages 创建聊天模板
	// 参数说明：
	//   - schema.FString：指定使用 FString 格式的占位符语法（{variable_name}）
	//   - schema.SystemMessage(systemTpl)：系统消息模板，定义助手的行为和上下文
	//   - schema.MessagesPlaceholder("message_histories", true)：消息占位符
	//     - "message_histories"：占位符名称，对应 Format 参数中的 key
	//     - true：表示该占位符是可选的，即使不提供也不会报错
	//   - schema.UserMessage("{user_query}")：用户消息模板
	chatTpl := prompt.FromMessages(schema.FString,
		schema.SystemMessage(systemTpl),
		schema.MessagesPlaceholder("message_histories", true),
		schema.UserMessage("{user_query}"),
	)

	// 调用 Format 方法将模板与具体值结合
	// map[string]any 中的 key 必须与模板中的占位符名称匹配
	// MessagesPlaceholder 会将 []*schema.Message 切片直接插入到消息列表中
	msgList, err := chatTpl.Format(context.Background(), map[string]any{
		"user_name":   "张三",
		"user_age":    "18",
		"user_gender": "男",
		"user_hobby":  "打篮球、打游戏",
		"message_histories": []*schema.Message{
			schema.UserMessage("我喜欢打羽毛球"),            // 历史用户消息
			schema.AssistantMessage("xxxxxxxx", nil), // 历史助手回复
		},
		"user_query": "请为我赋诗一首",
	})
	if err != nil {
		logs.Errorf("Format failed, err=%v", err)
		return
	}

	// 输出渲染后的消息列表
	logs.Infof("Rendered Messages:")
	for _, msg := range msgList {
		logs.Infof("- %v", msg)
	}
}
