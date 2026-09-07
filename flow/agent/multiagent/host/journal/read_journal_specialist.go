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

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/multiagent/host"
	"github.com/cloudwego/eino/schema"
)

// readJournal 打开指定日期的日记文件并返回文件读取器。
// 参数:
//   - dateStr: 日期字符串，格式为 2006-01-02
//
// 返回值:
//   - io.ReadCloser: 日记文件的读取器（调用方负责关闭）
//   - error: 文件不存在或打开失败时返回错误
func readJournal(dateStr string) (io.ReadCloser, error) {
	// get today's journal file path
	filePath, err := getJournalFilePath(dateStr)
	if err != nil {
		return nil, err
	}

	// open the journal file
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}

	// return the file as an io.ReadCloser
	return file, nil
}

// newReadJournalSpecialist 创建"读日记"专家。
// 该专家以流式（Streamable）方式返回当天日记文件的逐行内容，
// 以便主机（Host）或其他专家直接查看日记内容。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *host.Specialist: "读日记"专家
//   - error: 恒为 nil（若读取出错会在流内以错误消息返回）
func newReadJournalSpecialist(ctx context.Context) (*host.Specialist, error) {
	// create a new read journal specialist
	return &host.Specialist{
		AgentMeta: host.AgentMeta{
			Name:        "view_journal_content",
			IntendedUse: "let another agent view the content of the journal",
		},
		Streamable: func(ctx context.Context, input []*schema.Message, opts ...agent.AgentOption) (*schema.StreamReader[*schema.Message], error) {
			now := time.Now()
			dateStr := now.Format("2006-01-02")

			journal, err := readJournal(dateStr)
			if err != nil {
				return nil, err
			}

			reader, writer := schema.Pipe[*schema.Message](0)
			go func() {
				defer func() {
					if err := recover(); err != nil {
						fmt.Println("panic err:", err)
					}
				}()

				scanner := bufio.NewScanner(journal)
				scanner.Split(bufio.ScanLines)

				for scanner.Scan() {
					line := scanner.Text()
					message := &schema.Message{
						Role:    schema.Assistant,
						Content: line + "\n",
					}
					writer.Send(message, nil)
				}

				if err := scanner.Err(); err != nil {
					writer.Send(nil, err)
				}

				writer.Close()
			}()

			return reader, nil
		},
	}, nil
}
