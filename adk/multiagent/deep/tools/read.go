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
// 本文件实现 read_file 工具：按行范围读取文件内容。
// - readFileToolInfo：工具 schema（名称 "read_file"，参数 path/start_row/n_rows）；
// - NewReadFileTool：构造函数，接收 Operator；
// - InvokableRun：解析参数后用 python3 一行命令按行范围读取文件，返回格式化输出。
//   默认从第 1 行开始读 20 行；start_row 从 1 开始计数。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/tool/commandline: Operator 接口
// - github.com/cloudwego/eino/components/tool、schema: 工具接口与 ToolInfo
// - github.com/cloudwego/eino-examples/adk/multiagent/deep/utils: 格式化输出
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/deep/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// readFileToolInfo 定义 read_file 工具的 schema 信息
var readFileToolInfo = &schema.ToolInfo{
	Name: "read_file",
	Desc: `This tool is used for reading file content, with parameters including the file path, starting line, and the number of lines to read. Content will be truncated if it is too long.  
For xlsx files, each sheet's information will be returned sequentially upon a single call. If multiple sheets' information is needed, only one call is required. The call will return the headers, merged cell information, and the first n_rows of data for each sheet.`,
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"path": {
			Type:     schema.String,
			Desc:     "file absolute path",
			Required: true,
		},
		"start_row": {
			Type: schema.Integer,
			Desc: "The starting line defaults to 1, meaning reading begins from the first line.",
		},
		"n_rows": {
			Type: schema.Integer,
			Desc: "Number of rows to read, -1 means reading from start_row to the end of the file, default is 20 rows. For xlsx, xls, and xlsm files, the default is 10 rows.",
		},
	}),
}

// NewReadFileTool 构造 read_file 工具
func NewReadFileTool(op commandline.Operator) tool.InvokableTool {
	return &readFile{op: op}
}

// readFile 实现 tool.InvokableTool 接口
type readFile struct {
	op commandline.Operator
}

// Info 返回 read_file 工具的 schema 信息
func (r *readFile) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return readFileToolInfo, nil
}

// readFileInput read_file 工具的 JSON 输入参数
type readFileInput struct {
	Path     string `json:"path"`
	StartRow int    `json:"start_row"`
	NRows    int    `json:"n_rows"`
}

// InvokableRun 用 python3 一行命令按行范围读取文件，返回格式化输出
func (r *readFile) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	input := &readFileInput{}
	err := json.Unmarshal([]byte(argumentsInJSON), input)
	if err != nil {
		return "", err
	}
	if input.Path == "" {
		return "path can not be empty", nil
	}
	// 设置默认值
	if input.StartRow <= 0 {
		input.StartRow = 1
	}
	if input.NRows <= 0 {
		input.NRows = 20
	}
	o := tool.GetImplSpecificOptions(&options{op: r.op})
	// 用 python3 的 enumerate + open 按行范围读取
	cmd := fmt.Sprintf("python3 -c \"import sys; lines = (line for idx, line in enumerate(open(sys.argv[1], encoding='utf-8')) if %d <= idx < %d); print(''.join(lines))\" %s",
		input.StartRow, input.StartRow+input.NRows, input.Path)
	content, err := o.op.RunCommand(ctx, []string{cmd})
	if err != nil {
		if strings.HasPrefix(err.Error(), "internal error") {
			return err.Error(), nil
		}
		return "", err
	}
	return utils.FormatCommandOutput(content), nil
}
