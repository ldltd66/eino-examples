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
// 本文件实现 LocalOperator，为 Excel 代理提供本地文件系统与命令行执行能力：
// - ReadFile：读取指定路径文件内容并返回字符串；
// - WriteFile：将内容写入指定路径（权限 0666）；
// - IsDirectory/Exists：为简化实现，直接返回 true；
// - RunCommand：从 context 中取出工作目录，在对应平台上执行系统命令（Windows 用 cmd.exe /C，
//   其他系统用 /bin/sh -c），返回 stdout 与 stderr。
//
// 依赖关系：
// - github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/params: 工作目录参数读取
// - github.com/cloudwego/eino-ext/components/tool/commandline: Operator 接口与 CommandOutput
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/cloudwego/eino-examples/adk/multiagent/integration-excel-agent/params"
	"github.com/cloudwego/eino-ext/components/tool/commandline"
)

// LocalOperator 实现 commandline.Operator 接口，提供本地文件与命令行操作。
type LocalOperator struct{}

// ReadFile 读取指定路径文件，返回其文本内容（读取失败时返回错误信息而非 error）。
func (l *LocalOperator) ReadFile(ctx context.Context, path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error(), nil
	}
	return string(b), nil
}

// WriteFile 将内容写入指定路径（权限 0666，已存在则截断）。
func (l *LocalOperator) WriteFile(ctx context.Context, path, content string) error {
	return os.WriteFile(path, []byte(content), 0o666)
}

// IsDirectory 判断路径是否为目录（简化实现，始终返回 true）。
func (l *LocalOperator) IsDirectory(ctx context.Context, path string) (bool, error) {
	return true, nil
}

// Exists 判断路径是否存在（简化实现，始终返回 true）。
func (l *LocalOperator) Exists(ctx context.Context, path string) (bool, error) {
	return true, nil
}

// RunCommand 在工作目录中执行系统命令，返回 stdout 与 stderr。
// 工作目录从 context 参数中读取；Windows 使用 cmd.exe，其他平台使用 /bin/sh。
func (l *LocalOperator) RunCommand(ctx context.Context, command []string) (*commandline.CommandOutput, error) {
	wd, ok := params.GetTypedContextParams[string](ctx, params.WorkDirSessionKey)
	if !ok {
		return nil, fmt.Errorf("work dir not found")
	}

	var shellCmd []string
	switch runtime.GOOS {
	case "windows":
		// Windows 环境使用 cmd.exe
		shellCmd = append([]string{"cmd.exe", "/C"}, command...)
	default:
		// Unix 环境使用 /bin/sh
		shellCmd = []string{"/bin/sh", "-c", strings.Join(command, " ")}
	}

	cmd := exec.CommandContext(ctx, shellCmd[0], shellCmd[1:]...)
	cmd.Dir = wd

	outBuf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	err := cmd.Run()
	if err != nil {
		err = fmt.Errorf("internal error:\ncommand: %v\n\nerr: %v\n\nexec error: %v", cmd.String(), err, errBuf.String())
		return nil, err
	}
	return &commandline.CommandOutput{
		Stdout: outBuf.String(),
		Stderr: errBuf.String(),
	}, nil
}
