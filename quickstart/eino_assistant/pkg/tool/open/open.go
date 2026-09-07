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

// 本包实现"打开文件/目录/网址"工具，作为 Agent 可调用的一个 BaseTool。
// 使用系统默认应用打开 URI，跨平台支持 Windows / macOS / Linux。
package open

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// OpenFileToolImpl 是打开工具的实现体，持有配置。
type OpenFileToolImpl struct {
	config *OpenFileToolConfig
}

// OpenFileToolConfig 是打开工具的配置（此处无额外参数）。
type OpenFileToolConfig struct{}

// defaultOpenFileToolConfig 返回默认配置。
func defaultOpenFileToolConfig(ctx context.Context) (*OpenFileToolConfig, error) {
	config := &OpenFileToolConfig{}
	return config, nil
}

// NewOpenFileTool 创建打开 BaseTool，config 为空时使用默认配置。
func NewOpenFileTool(ctx context.Context, config *OpenFileToolConfig) (tn tool.BaseTool, err error) {
	if config == nil {
		config, err = defaultOpenFileToolConfig(ctx)
		if err != nil {
			return nil, err
		}
	}
	t := &OpenFileToolImpl{config: config}
	tn, err = t.ToEinoTool()
	if err != nil {
		return nil, err
	}
	return tn, nil
}

// ToEinoTool 通过结构推断（InferTool）把 Invoke 方法包装为标准的 InvokableTool。
func (of *OpenFileToolImpl) ToEinoTool() (tool.InvokableTool, error) {
	return utils.InferTool("open", "open a file/dir/web url in the system by default application", of.Invoke)
}

// Invoke 打开指定的 URI：URL 直接交给系统默认应用；file:// 路径先校验文件存在再打开。
func (of *OpenFileToolImpl) Invoke(ctx context.Context, req OpenReq) (res OpenRes, err error) {
	if req.URI == "" {
		res.Message = "uri is required"
		return res, nil
	}

	// 如果是文件或目录，检查其是否存在
	if isFilePath(req.URI) {
		req.URI = strings.TrimPrefix(req.URI, "file:///")
		if _, err := os.Stat(req.URI); err != nil {
			res.Message = fmt.Sprintf("file not exists: %s", req.URI)
			return res, nil
		}
	}

	err = openURI(req.URI)
	if err != nil {
		res.Message = fmt.Sprintf("failed to open %s: %s", req.URI, err.Error())
		return res, nil
	}

	res.Message = fmt.Sprintf("success, open %s", req.URI)
	return res, nil
}

// OpenReq 是工具的请求结构。
type OpenReq struct {
	URI string `json:"uri" jsonschema_description:"The uri of the file/dir/web url to open"`
}

// OpenRes 是工具的响应结构。
type OpenRes struct {
	Message string `json:"message" jsonschema_description:"The message of the operation"`
}

// openURI 按操作系统选择命令调用系统默认应用打开 URI。
func openURI(uri string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", uri)
	case "darwin":
		cmd = exec.Command("open", uri)
	case "linux":
		cmd = exec.Command("xdg-open", uri)
	default:
		return fmt.Errorf("Unsupported Platform")
	}
	return cmd.Run()
}

// isFilePath 判断 URI 是否为 file:// 方案，即本地文件/目录路径。
func isFilePath(path string) bool {
	s, err := url.Parse(path)
	return err == nil && s.Scheme == "file" && s.Path != ""
}
