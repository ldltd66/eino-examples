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

// 本包实现"Git 仓库克隆/拉取"工具，作为 Agent 可调用的一个 BaseTool。
// 支持两种动作：clone（克隆仓库到本地）、pull（拉取已有仓库的最新代码）。
// 仓库默认克隆到 ./data/repos 目录下。
package gitclone

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// GitCloneFileImpl 是仓库克隆工具的实现体，持有配置。
type GitCloneFileImpl struct {
	config *GitCloneFileConfig
}

// GitCloneFileConfig 配置工具；BaseDir 是仓库保存的根目录。
type GitCloneFileConfig struct {
	BaseDir string
}

// defaultGitCloneFileConfig 返回默认配置，仓库保存到 ./data/repos。
func defaultGitCloneFileConfig(ctx context.Context) (*GitCloneFileConfig, error) {
	config := &GitCloneFileConfig{
		BaseDir: "./data/repos",
	}
	return config, nil
}

// NewGitCloneFile 创建仓库克隆 BaseTool，config 为空时使用默认配置。
func NewGitCloneFile(ctx context.Context, config *GitCloneFileConfig) (tn tool.BaseTool, err error) {
	if config == nil {
		config, err = defaultGitCloneFileConfig(ctx)
		if err != nil {
			return nil, err
		}
	}
	if config.BaseDir == "" {
		return nil, fmt.Errorf("base dir cannot be empty")
	}
	t := &GitCloneFileImpl{config: config}
	tn, err = t.ToEinoTool()
	if err != nil {
		return nil, err
	}
	return tn, nil
}

// ToEinoTool 通过结构推断（InferTool）把 Invoke 方法包装为标准的 BaseTool。
func (g *GitCloneFileImpl) ToEinoTool() (tool.BaseTool, error) {
	return utils.InferTool("gitclone", "git clone or pull a repository", g.Invoke)
}

// Invoke 校验 URL 合法后执行 clone 或 pull：
// clone 目标不存在时执行 git clone；pull 目标必须已存在，执行 git pull。
func (g *GitCloneFileImpl) Invoke(ctx context.Context, req *GitCloneRequest) (res *GitCloneResponse, err error) {
	res = &GitCloneResponse{}

	if req.Url == "" {
		res.Error = "URL cannot be empty"
		return res, nil
	}

	valid, cloneURL := isValidGitURL(req.Url)
	if !valid {
		res.Error = fmt.Sprintf("Invalid Git URL format: %s", req.Url)
		return res, nil
	}

	repoDir, repoName := extractRepoDir(cloneURL)
	repoDir = filepath.Join(g.config.BaseDir, repoDir)
	repoPath := filepath.Join(repoDir, repoName)

	if err := os.MkdirAll(g.config.BaseDir, 0o755); err != nil {
		res.Error = fmt.Sprintf("Failed to create directory: %v", err)
		return res, nil
	}

	if req.Action == GitCloneActionClone {
		if _, err := os.Stat(repoPath); err == nil {
			res.Error = "Repository already exists"
			return res, nil
		}

		cmd := exec.CommandContext(ctx, "git", "clone", cloneURL, repoPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			res.Error = fmt.Sprintf("Clone failed: %v, output: %s", err, output)
			return res, nil
		}
	} else if req.Action == GitCloneActionPull {
		if _, err := os.Stat(repoPath); os.IsNotExist(err) {
			res.Error = fmt.Sprintf("repo does not exist: %s", repoPath)
			return res, nil
		}

		cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "pull")
		if output, err := cmd.CombinedOutput(); err != nil {
			res.Error = fmt.Sprintf("Pull failed: %v, output: %s", err, output)
			return res, nil
		}

	}

	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		res.Error = fmt.Sprintf("failed to get absolute [%s] path: %v", repoPath, err)
		return res, nil
	}
	res.Message = fmt.Sprintf("success, repo path: %s", absPath)
	return res, nil
}

// isValidGitURL 验证 Git URL 格式并返回标准化的克隆地址。
// 支持 SSH 格式（git@domain:group/repo）与 HTTP(S) 格式，
// 裸写域名/路径时自动补齐 https:// 前缀，统一补充 .git 后缀。
func isValidGitURL(url string) (bool, string) {
	cleanURL := strings.TrimSuffix(url, ".git")

	parts := strings.Split(cleanURL, "/")
	if len(parts) < 2 {
		return false, ""
	}

	var standardURL string
	switch {
	// SSH 格式: git@domain:group/repo
	case strings.HasPrefix(url, "git@"):
		if strings.Contains(url, ":") {
			return true, withGit(url) // 已经是标准 SSH 格式
		}
		return false, ""

	// 完整 HTTPS 格式: https://domain/group/repo
	case strings.HasPrefix(url, "http://"), strings.HasPrefix(url, "https://"):
		return true, withGit(url) // 已经是标准 HTTPS 格式

	default:
		standardURL = "https://" + withGit(url)
	}

	return true, standardURL
}

// withGit 保证 URL 以 .git 结尾（用于标准化克隆地址）。
func withGit(url string) string {
	if !strings.HasSuffix(url, ".git") {
		url += ".git"
	}
	return url
}

// extractRepoDir 从 URL 中拆出组织/分组名与仓库名，用于构造本地目录结构。
func extractRepoDir(url string) (string, string) {
	parts := strings.Split(url, "/")
	repoDir := parts[len(parts)-2]
	repoName := strings.TrimSuffix(parts[len(parts)-1], ".git")
	return repoDir, repoName
}

// GitCloneAction 表示仓库操作动作类型。
type GitCloneAction string

const (
	GitCloneActionClone GitCloneAction = "clone"
	GitCloneActionPull  GitCloneAction = "pull"
)

// GitCloneRequest 是工具的请求结构。
type GitCloneRequest struct {
	Url    string         `json:"url" jsonschema_description:"The URL of the repository to clone"`
	Action GitCloneAction `json:"action" jsonschema_description:"The action to perform, 'clone' or 'pull'"`
}

// GitCloneResponse 是工具的响应结构。
type GitCloneResponse struct {
	Message string `json:"message"`
	Error   string `json:"error"`
}
