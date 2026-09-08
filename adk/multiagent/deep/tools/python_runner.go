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
// 本文件实现 python_runner 工具：将 Python 代码写入工作目录并执行。
// - tryExtractCodeSnippet：从模型输出中提取代码（支持 ```python...``` 块、
//   任意 ```...``` 块、或裸代码），并反转义换行/引号等字符；
// - extractCodeSnippet：正则匹配 ```python 或 ``` 代码块；
// - NewPythonRunnerTool：构造函数，使用 Operator 执行代码；
// - InvokableRun：提取代码 → 写入 <taskID>.py → 用 python 可执行文件运行 → 返回输出。
//
// 依赖关系：
// - github.com/cloudwego/eino-ext/components/tool/commandline: Operator 与 CommandOutput
// - github.com/cloudwego/eino/components/tool、schema: 工具接口与 ToolInfo
// - github.com/json-iterator/go: 高性能 JSON 解析
// - github.com/cloudwego/eino-examples/adk/multiagent/deep/{params,utils}:
//   任务 ID/工作目录读取、输出格式化
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/deep/utils"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	jsoniter "github.com/json-iterator/go"

	"github.com/cloudwego/eino-examples/adk/multiagent/deep/params"
)

// toolPythonRunnerInfo 定义 python_runner 工具的 schema 信息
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

// NewPythonRunnerTool 构造 python_runner 工具
func NewPythonRunnerTool(op commandline.Operator) tool.InvokableTool {
	return &pythonRunnerTool{op: op}
}

// pythonRunnerTool 实现 tool.InvokableTool 接口
type pythonRunnerTool struct {
	op commandline.Operator
}

// Info 返回 python_runner 工具的 schema 信息
func (p *pythonRunnerTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return toolPythonRunnerInfo, nil
}

// InvokableRun 提取代码 → 写入文件 → 执行 → 返回格式化输出
func (p *pythonRunnerTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	// 从模型输出中提取并反转义代码
	code := tryExtractCodeSnippet(argumentsInJSON)
	if code == "" {
		return "", fmt.Errorf("python code is empty, original=%s", argumentsInJSON)
	}
	taskID := params.MustGetContextParams[string](ctx, params.TaskIDKey)
	wd, ok := params.GetTypedContextParams[string](ctx, params.WorkDirSessionKey)
	if !ok {
		return "", fmt.Errorf("work dir not found")
	}
	filePath := filepath.Join(wd, fmt.Sprintf("%s.py", taskID))

	// 写入 Python 文件
	if err := p.op.WriteFile(ctx, filePath, code); err != nil {
		return fmt.Sprintf("failed to create python file %s: %v", filePath, err), nil
	}

	// 执行 Python 脚本（可配置可执行文件路径）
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

// tryExtractCodeSnippet 尝试从 JSON 参数或裸字符串中提取 Python 代码并反转义。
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

	// 提取代码块内容
	rawCode := extractCodeSnippet(codeToProcess)
	// 反转义转义字符（\n → 换行，\" → " 等）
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

// extractCodeSnippet 用正则从模型输出中提取代码块：
// 优先匹配 ```python...```，其次 ```...```，最后取整段文本。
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
