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
// 本文件实现 bash 工具：在本地 bash shell 中执行命令并返回输出。
// - bashToolInfo：工具 schema（名称 "bash"，参数 command）；
// - NewBashTool：构造函数，接收 commandline.Operator 用于实际执行；
// - InvokableRun：解析 JSON 参数，调用 Operator.RunCommand 执行命令，
//   返回格式化的 stdout/stderr，内部错误作为字符串返回（不触发 retry）。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/tool/commandline: Operator 与 CommandOutput
// - github.com/cloudwego/eino/components/tool、schema: 工具接口与 ToolInfo
// - github.com/cloudwego/eino-examples/adk/multiagent/deep/utils: 格式化输出
package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/deep/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// bashToolInfo 定义 bash 工具的 schema 信息
var bashToolInfo = &schema.ToolInfo{
	Name: "bash",
	Desc: `Run commands in a bash shell
* When invoking this tool, the contents of the \"command\" parameter does NOT need to be XML-escaped.
* You don't have access to the internet via this tool.
* You do have access to a mirror of common linux and python packages via apt and pip.
* State is persistent across command calls and discussions with the user.
* To inspect a particular line range of a file, e.g. lines 10-25, try 'sed -n 10,25p /path/to/the/file'.
* Please avoid commands that may produce a very large amount of output.
* Please run long lived commands in the background, e.g. 'sleep 10 &' or start a server in the background.`,
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"command": {
			Type:     "string",
			Desc:     "The command to execute",
			Required: true,
		},
	}),
}

// NewBashTool 构造 bash 工具，使用给定的 Operator 执行命令
func NewBashTool(op commandline.Operator) tool.InvokableTool {
	return &bashTool{op: op}
}

// bashTool 实现 tool.InvokableTool 接口
type bashTool struct {
	op commandline.Operator
}

// Info 返回 bash 工具的 schema 信息
func (b *bashTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return bashToolInfo, nil
}

// shellInput bash 工具的 JSON 输入参数
type shellInput struct {
	Command string `json:"command"`
}

// InvokableRun 执行 bash 命令：解析参数 → 调用 Operator.RunCommand → 格式化输出
func (b *bashTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	input := &shellInput{}
	err := json.Unmarshal([]byte(argumentsInJSON), input)
	if err != nil {
		return "", err
	}
	if len(input.Command) == 0 {
		return "command cannot be empty", nil
	}
	o := tool.GetImplSpecificOptions(&options{b.op}, opts...)
	cmd, err := o.op.RunCommand(ctx, []string{input.Command})
	if err != nil {
		if strings.HasPrefix(err.Error(), "internal error") {
			return err.Error(), nil
		}
		return "", err
	}
	return utils.FormatCommandOutput(cmd), nil
}
