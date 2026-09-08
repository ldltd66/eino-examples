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
// 本文件实现 bash 工具，通过 commandline.Operator 在本地执行 shell 命令，
// 并将命令结果（stdout/stderr/退出码）格式化为对模型友好的字符串返回。
// 支持在多次调用之间保持状态（持久化工作目录环境）。
package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// bashToolInfo 描述 bash 工具的名称、用途与参数。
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

// NewBashTool 创建 bash 工具实例。
func NewBashTool(op commandline.Operator) tool.InvokableTool {
	return &bashTool{op: op}
}

// bashTool bash 工具的底层实现。
type bashTool struct {
	op commandline.Operator
}

// Info 返回 bash 工具的描述信息。
func (b *bashTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return bashToolInfo, nil
}

// shellInput 解析 bash 工具入参中的命令。
type shellInput struct {
	Command string `json:"command"`
}

// InvokableRun 执行 bash 命令并返回格式化后的输出。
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
