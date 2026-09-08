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
// 本文件实现 python_runner 工具：将模型给出的 Python 代码写入工作目录下的
// 脚本文件（以 TaskID 命名）并执行，返回执行结果。
// 代码参数须用 ```python ...``` Markdown 代码块包裹；工具会从参数中提取代码、
// 处理转义序列，并通过环境变量 EXCEL_AGENT_PYTHON_EXECUTABLE_PATH 指定的
// Python 解释器（默认 "python"）执行。
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	jsoniter "github.com/json-iterator/go"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/params"
)

// toolPythonRunnerInfo 描述 python_runner 工具的名称、用途与参数。
var toolPythonRunnerInfo = &schema.ToolInfo{
	Name: "python_runner",
	Desc: `Write Python code to a file and execute it, and return the execution result. 
Code would be overwritten to the same file when this tool is called multiple times.`,
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"code": {
			Type: "string",
			Desc: "Python code to be executed. " +
				"The code MUST be enclosed in a Markdown code block starting with ```python and ending with ```. " +
				"CRITICAL: The code within the block must be a raw, multi-line string with real newlines. " +
				"It MUST NOT be a JSON-escaped string containing literal '\\n' or '\\\"' sequences. " +
				"The code must be ready for direct execution without any unescaping. " +
				"Do not generate code comments.",
			Required: true,
		},
	}),
}

// NewPythonRunnerTool 创建 python_runner 工具实例。
func NewPythonRunnerTool(op commandline.Operator) tool.InvokableTool {
	return &pythonRunnerTool{op: op}
}

// pythonRunnerTool python_runner 工具的底层实现。
type pythonRunnerTool struct {
	op commandline.Operator
}

// Info 返回 python_runner 工具的描述信息。
func (p *pythonRunnerTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return toolPythonRunnerInfo, nil
}

// InvokableRun 将 Python 代码写入脚本文件并执行。
func (p *pythonRunnerTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	code := tryExtractCodeSnippet(argumentsInJSON)
	if code == "" {
		return "", fmt.Errorf("python code is empty, original=%s", argumentsInJSON)
	}
	taskID := params.MustGetContextParams[string](ctx, params.TaskIDKey)
	wd, ok := params.GetTypedContextParams[string](ctx, params.WorkDirSessionKey)
	if !ok {
		return "", fmt.Errorf("work dir not found")
	}
	// 使用 TaskID 命名脚本文件并写入工作目录
	filePath := filepath.Join(wd, fmt.Sprintf("%s.py", taskID))

	if err := p.op.WriteFile(ctx, filePath, code); err != nil {
		return fmt.Sprintf("failed to create python file %s: %v", filePath, err), nil
	}

	// 通过环境变量指定 Python 解释器路径，默认使用 "python"
	pyExecutablePath := os.Getenv("EXCEL_AGENT_PYTHON_EXECUTABLE_PATH")
	if pyExecutablePath == "" {
		pyExecutablePath = "python"
	}
	result, err := p.op.RunCommand(ctx, []string{pyExecutablePath, filePath})
	if err != nil {
		if strings.HasPrefix(err.Error(), "internal error") {
			return err.Error(), nil
		}
		return "", fmt.Errorf("execute error: %w", err)
	}
	return utils.FormatCommandOutput(result), nil
}

// tryExtractCodeSnippet 从工具入参（JSON 或原始文本）中提取并反转义 Python 代码。
func tryExtractCodeSnippet(res string) string {
	var input struct {
		Code string `json:"code"`
	}

	var codeToProcess string
	err := jsoniter.Unmarshal([]byte(res), &input)
	if err != nil {
		codeToProcess = res
	} else {
		codeToProcess = input.Code
	}

	// 提取代码块内容（首选 ```python 块，备选通用代码块）
	rawCode := extractCodeSnippet(codeToProcess)
	unescapedCode := strings.NewReplacer(
		"\\\\", "\\",
		"\\n", "\n",
		"\\r", "\r",
		"\\t", "\t",
		"\\\"", "\"",
		"\\'", "'",
	).Replace(rawCode)

	return unescapedCode
}

// extractCodeSnippet 从文本中提取 Markdown 代码块内容（优先 python 代码块）。
func extractCodeSnippet(res string) string {
	codePattern := regexp.MustCompile("(?s)```python\\s*(.*?)\\s*```")
	codeMatch := codePattern.FindStringSubmatch(res)

	if len(codeMatch) > 1 {
		return strings.TrimSpace(codeMatch[1])
	} else {
		fallbackPattern := regexp.MustCompile("(?s)```\\s*(.*?)\\s*```")
		fallbackMatch := fallbackPattern.FindStringSubmatch(res)
		if len(fallbackMatch) > 1 {
			return strings.TrimSpace(fallbackMatch[1])
		} else {
			return strings.TrimSpace(res)
		}
	}
}
