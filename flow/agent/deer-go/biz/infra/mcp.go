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

package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/RanFeng/ilog"
	"github.com/mark3labs/mcp-go/client"
	mcptransport "github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/cloudwego/eino-examples/flow/agent/deer-go/conf"
)

// transportStdio / transportSSE 分别为配置中识别的两种 MCP 传输类型标识。
const (
	transportStdio = "stdio"
	transportSSE   = "sse"
)

// MCPServer 保存已初始化完成的 MCP 客户端（key 为服务名）。
var MCPServer map[string]client.MCPClient

// InitMCP 初始化全部 MCP 客户端并存入全局变量 MCPServer；失败时 panic。
func InitMCP() {
	var err error
	MCPServer, err = CreateMCPClients()
	if err != nil {
		panic(err)
	}
}

// MCPConfig 是一个可迁移的 MCP 配置结构（mcpServers 字段兼容 VS Code 风格配置）。
type MCPConfig struct {
	MCPServers map[string]ServerConfigWrapper `json:"mcpServers"`
}

// ServerConfig 是 MCP 服务器配置的通用接口，通过 GetType 区分 STDIO 或 SSE 类型。
type ServerConfig interface {
	GetType() string
}

// STDIOServerConfig 描述通过标准输入输出（stdio）进程交换数据、以子进程方式启动的
// MCP 服务器配置：启动命令、参数与环境变量。
type STDIOServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

// GetType 返回 STDIO 传输类型标识。
func (s STDIOServerConfig) GetType() string {
	return transportStdio
}

// SSEServerConfig 描述基于 HTTP 的 SSE 传输 MCP 服务器配置：服务地址与自定义请求头。
type SSEServerConfig struct {
	Url     string   `json:"url"`
	Headers []string `json:"headers,omitempty"`
}

// GetType 返回 SSE 传输类型标识。
func (s SSEServerConfig) GetType() string {
	return transportSSE
}

// ServerConfigWrapper 将具体的 ServerConfig 实现封装为一层，便于 JSON 反序列化
// 时根据 URL 字段是否存在自动识别成 SSE 或 STDIO 配置。
type ServerConfigWrapper struct {
	Config ServerConfig
}

// UnmarshalJSON 根据 JSON 中是否含 url 字段自动判断配置类型：
// 有 url 当作 SSE 服务器，否则当作 STDIO 服务器。
func (w *ServerConfigWrapper) UnmarshalJSON(data []byte) error {
	var typeField struct {
		Url string `json:"url"`
	}

	if err := json.Unmarshal(data, &typeField); err != nil {
		return err
	}
	if typeField.Url != "" {
		// If the URL field is present, treat it as an SSE server
		var sse SSEServerConfig
		if err := json.Unmarshal(data, &sse); err != nil {
			return err
		}
		w.Config = sse
	} else {
		// Otherwise, treat it as a STDIOServerConfig
		var stdio STDIOServerConfig
		if err := json.Unmarshal(data, &stdio); err != nil {
			return err
		}
		w.Config = stdio
	}

	return nil
}

// MarshalJSON 序列化时直接输出内部 Config 的 JSON。
func (w ServerConfigWrapper) MarshalJSON() ([]byte, error) {
	return json.Marshal(w.Config)
}

// CreateMCPClients 依据全局 DeerConfig 中配置的全部 MCP 服务器创建客户端并完成握手
// 初始化。任一服务器创建/初始化失败时，会关闭已创建的客户端并返回错误。
// 返回值:
//   - map[string]client.MCPClient: 服务名到客户端实例的映射
//   - error: 创建/初始化失败的错误
func CreateMCPClients() (map[string]client.MCPClient, error) {
	// 将 DeerConfig 转换为 MCPConfig
	mcpConfig := &MCPConfig{
		MCPServers: make(map[string]ServerConfigWrapper),
	}

	for name, server := range conf.Config.MCP.Servers {
		mcpConfig.MCPServers[name] = ServerConfigWrapper{
			Config: STDIOServerConfig{
				Command: server.Command,
				Args:    server.Args,
				Env:     server.Env,
			},
		}
	}

	clients := make(map[string]client.MCPClient)

	for name, server := range mcpConfig.MCPServers {
		var mcpClient client.MCPClient
		var err error
		ilog.EventInfo(context.Background(), "load mcp client", name, server.Config.GetType())
		if server.Config.GetType() == transportSSE {
			sseConfig := server.Config.(SSEServerConfig)

			options := []mcptransport.ClientOption{}

			if sseConfig.Headers != nil {
				// Parse headers from the conf
				headers := make(map[string]string)
				for _, header := range sseConfig.Headers {
					parts := strings.SplitN(header, ":", 2)
					if len(parts) == 2 {
						key := strings.TrimSpace(parts[0])
						value := strings.TrimSpace(parts[1])
						headers[key] = value
					}
				}
				options = append(options, client.WithHeaders(headers))
			}

			sseClient, err := client.NewSSEMCPClient(
				sseConfig.Url,
				options...,
			)
			if err == nil {
				err = sseClient.Start(context.Background())
				mcpClient = sseClient
			}
		} else {
			stdioConfig := server.Config.(STDIOServerConfig)
			var env []string
			for k, v := range stdioConfig.Env {
				env = append(env, fmt.Sprintf("%s=%s", k, v))
			}
			mcpClient, err = client.NewStdioMCPClient(
				stdioConfig.Command,
				env,
				stdioConfig.Args...)
		}
		if err != nil {
			for _, c := range clients {
				_ = c.Close()
			}
			return nil, fmt.Errorf(
				"failed to create MCP client for %s: %w",
				name,
				err,
			)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		ilog.EventInfo(ctx, "Initializing server...", "name", name)
		initRequest := mcp.InitializeRequest{}
		initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
		initRequest.Params.ClientInfo = mcp.Implementation{
			Name:    "mcphost",
			Version: "0.1.0",
		}
		initRequest.Params.Capabilities = mcp.ClientCapabilities{}

		_, err = mcpClient.Initialize(ctx, initRequest)
		if err != nil {
			_ = mcpClient.Close()
			for _, c := range clients {
				_ = c.Close()
			}
			return nil, fmt.Errorf(
				"failed to initialize MCP client for %s: %w",
				name,
				err,
			)
		}

		clients[name] = mcpClient
	}

	return clients, nil
}
