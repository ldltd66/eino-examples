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
// 本文件实现 read_file 工具，通过 commandline.Operator 读取文件内容。
// 参数包括文件路径、起始行与读取行数；内容过长会被截断。
// 对于 xlsx 文件，单次调用会按顺序返回每个 sheet 的表头、合并单元格
// 信息及前 n_rows 行数据。
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// readFileToolInfo 描述 read_file 工具的名称、用途与参数。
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

// NewReadFileTool 创建 read_file 工具实例。
func NewReadFileTool(op commandline.Operator) tool.InvokableTool {
	return &readFile{op: op}
}

// readFile read_file 工具的底层实现。
type readFile struct {
	op commandline.Operator
}

// Info 返回 read_file 工具的描述信息。
func (r *readFile) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return readFileToolInfo, nil
}

// readFileInput 解析 read_file 工具入参。
type readFileInput struct {
	Path     string `json:"path"`
	StartRow int    `json:"start_row"`
	NRows    int    `json:"n_rows"`
}

// InvokableRun 读取指定文件的指定行区间并返回内容。
func (r *readFile) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	input := &readFileInput{}
	err := json.Unmarshal([]byte(argumentsInJSON), input)
	if err != nil {
		return "", err
	}
	if input.Path == "" {
		return "path can not be empty", nil
	}
	if input.StartRow <= 0 {
		input.StartRow = 1
	}
	if input.NRows <= 0 {
		input.NRows = 20
	}
	o := tool.GetImplSpecificOptions(&options{op: r.op})
	// 通过 python3 脚本按行读取文件指定区间（start_row 至 start_row+n_rows）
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
