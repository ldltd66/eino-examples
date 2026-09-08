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
// 本文件创建"审查并编辑"示例的基础工具 BookTicket，
// 工具输入为 bookInput（地点、乘客姓名、乘客电话号码），返回固定 "success"。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断辅助
package main

import (
	"context"
	"log"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// bookInput 定义 BookTicket 工具的输入参数结构。
type bookInput struct {
	Location             string `json:"location"`               // 目的地
	PassengerName        string `json:"passenger_name"`         // 乘客姓名
	PassengerPhoneNumber string `json:"passenger_phone_number"` // 乘客电话号码
}

// NewBookTicketTool 创建并返回 BookTicket 工具。
//
// 返回值：
//   - tool.InvokableTool: 可调用的预订工具（调用返回 "success"）
func NewBookTicketTool() tool.InvokableTool {
	t, err := utils.InferTool(
		"BookTicket",
		"this tool can book ticket of the specific location",
		func(ctx context.Context, input bookInput) (string, error) {
			return "success", nil
		},
	)
	if err != nil {
		log.Fatal(err)
	}
	return t
}
