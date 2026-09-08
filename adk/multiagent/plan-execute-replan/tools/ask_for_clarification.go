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
// 本文件提供"澄清提问"工具 ask_for_clarification：当用户的请求含糊不清、
// 缺少必要信息（例如书籍类型）时，代理调用此工具在终端向用户提出一个问题，
// 并把用户的回答作为工具输出返回给代理，从而让后续工具能有效使用。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断辅助
package tools

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// AskForClarificationInput 定义澄清工具的入参：要向用户提出的具体问题。
type AskForClarificationInput struct {
	Question string `json:"question" jsonschema_description:"The specific question you want to ask the user to get the missing information"`
}

// NewAskForClarificationTool 创建澄清提问工具。
// 调用时打印问题，从标准输入读取用户回答并作为结果返回。
//
// 返回值：
//   - tool.InvokableTool: 澄清提问工具
func NewAskForClarificationTool() tool.InvokableTool {
	t, err := utils.InferOptionableTool(
		"ask_for_clarification",
		"Call this tool when the user's request is ambiguous or lacks the necessary information to proceed. Use it to ask a follow-up question to get the details you need, such as the book's genre, before you can use other tools effectively.",
		func(ctx context.Context, input *AskForClarificationInput, opts ...tool.Option) (output string, err error) {
			// 在终端向用户提问并读取回答
			fmt.Printf("\nQuestion: %s\n", input.Question)
			scanner := bufio.NewScanner(os.Stdin)
			fmt.Print("\nyour input here: ")
			scanner.Scan()
			fmt.Println()
			nInput := scanner.Text()
			return nInput, nil
		})
	if err != nil {
		log.Fatal(err)
	}
	return t
}
