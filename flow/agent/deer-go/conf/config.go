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

// Package conf 负责加载 Deer-Go 应用的 YAML 配置文件（conf/deer-go.yaml）。
// 配置项包括：MCP 服务端配置、大模型配置、多 Agent 运行参数（最大规划轮数、最大步数）。
package conf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/RanFeng/ilog"
	"gopkg.in/yaml.v3"
)

// DeerConfig 是对应 deer-go.yaml 的配置结构体。
// 定义一个结构体来解析 YAML 文件中的 mcp.servers 部分。
// 字段说明:
//   - MCP.Servers: 各 MCP 服务端的启动命令、参数与环境变量
//   - Model: 默认模型、API Key、Base URL
//   - Setting: MaxPlanIterations（规划的最大迭代轮数）、MaxStepNum（最大执行步数）
type DeerConfig struct {
	MCP struct {
		Servers map[string]struct {
			Command string            `yaml:"command"`
			Args    []string          `yaml:"args"`
			Env     map[string]string `yaml:"env,omitempty"`
		} `yaml:"servers"`
	} `yaml:"mcp"`
	Model struct {
		DefaultModel string `yaml:"default_model"`
		APIKey       string `yaml:"api_key"`
		BaseURL      string `yaml:"base_url"`
	} `yaml:"model"`
	Setting struct {
		MaxPlanIterations int `yaml:"max_plan_iterations"`
		MaxStepNum        int `yaml:"max_step_num"`
	} `yaml:"setting"`
}

// Config 保存全局加载后的配置，应用程序通过 conf.Config 读取。
var Config *DeerConfig = &DeerConfig{}

// LoadDeerConfig 从当前工作目录下的 conf/deer-go.yaml 读取并解析配置到全局 Config。
// 该函数会在启动阶段调用；文件缺失、读取失败或解析失败时会 panic。
// 参数:
//   - ctx: 上下文（用于打印加载日志）
func LoadDeerConfig(ctx context.Context) {
	dir, err := os.Getwd()
	if err != nil {
		panic(fmt.Sprintf("获取当前工作目录失败: %v", err))
	}

	// 构建模板文件路径
	configPath := filepath.Join(dir, "conf", "deer-go.yaml")

	// 读取 YAML 文件内容
	configData, err := os.ReadFile(configPath)
	if err != nil {
		panic(fmt.Sprintf("读取配置文件 %s 失败: %v", configPath, err))
	}

	var deerConfig DeerConfig
	if err := yaml.Unmarshal(configData, &deerConfig); err != nil {
		panic(fmt.Sprintf("解析配置文件 %s 失败: %v", configPath, err))
	}

	ilog.EventInfo(ctx, "load_config", "conf", deerConfig)

	//// 将 DeerConfig 转换为 MCPConfig
	//mcpConfig := &MCPConfig{
	//	MCPServers: make(map[string]ServerConfigWrapper),
	//}
	//for name, server := range deerConfig.MCP.Servers {
	//	stdioConfig := STDIOServerConfig{
	//		Command: server.Command,
	//		Args:    server.Args,
	//		Env:     server.Env,
	//	}
	//	mcpConfig.MCPServers[name] = ServerConfigWrapper{
	//		Config: stdioConfig,
	//	}
	//}
	Config = &deerConfig
}
