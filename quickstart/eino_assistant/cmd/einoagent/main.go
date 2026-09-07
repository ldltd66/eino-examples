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

// einoagent 是 eino-assistant 的 Web 服务入口程序。
//
// 通过 Hertz 框架启动 HTTP 服务，对外提供两组 API：
//   - /task/*   : 任务管理相关接口（增删改查待办任务）
//   - /agent/*  : Agent 对话相关接口（基于 ReAct + RAG 的智能助手）
//
// 启动前必须配置环境变量：ARK_CHAT_MODEL、ARK_EMBEDDING_MODEL、ARK_API_KEY。
// 默认监听 127.0.0.1:8080，可通过 PORT / HOST 环境变量覆盖。
// 若配置了 APMPLUS_APP_KEY，则自动启用火山引擎应用性能监控（APMPlus）。
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/cloudwego/eino-ext/devops"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/hertz-contrib/obs-opentelemetry/provider"
	hertztracing "github.com/hertz-contrib/obs-opentelemetry/tracing"
	"go.opentelemetry.io/otel/attribute"

	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/cmd/einoagent/agent"
	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/cmd/einoagent/task"
	"github.com/cloudwego/eino-examples/quickstart/eino_assistant/pkg/env"
)

// init 在程序启动时执行 Eino 可视化调试初始化，并检查必需的环境变量。
func init() {
	if os.Getenv("EINO_DEBUG") != "false" {
		err := devops.Init(context.Background())
		if err != nil {
			log.Printf("[eino dev] init failed, err=%v", err)
		}
	}

	// 检查一些必要的环境变量
	env.MustHasEnvs("ARK_CHAT_MODEL", "ARK_EMBEDDING_MODEL", "ARK_API_KEY")
}

func main() {
	// 获取端口
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	host := os.Getenv("HOST")
	if host == "" {
		// 本示例未做鉴权；默认仅绑定本地地址。
		host = "127.0.0.1"
	}

	// 创建 Hertz 服务器
	h := server.Default(server.WithHostPorts(host + ":" + port))

	h.Use(LogMiddleware())

	if os.Getenv("APMPLUS_APP_KEY") != "" {
		region := os.Getenv("APMPLUS_REGION")
		if region == "" {
			region = "cn-beijing"
		}
		_ = provider.NewOpenTelemetryProvider(
			provider.WithServiceName("eino-assistant"),
			provider.WithExportEndpoint(fmt.Sprintf("apmplus-%s.volces.com:4317", region)),
			provider.WithInsecure(),
			provider.WithHeaders(map[string]string{"X-ByteAPM-AppKey": os.Getenv("APMPLUS_APP_KEY")}),
			provider.WithResourceAttribute(attribute.String("apmplus.business_type", "llm")),
		)
		tracer, cfg := hertztracing.NewServerTracer()
		h = server.Default(server.WithHostPorts(host+":"+port), tracer)
		h.Use(LogMiddleware(), hertztracing.ServerMiddleware(cfg))
	}

	// 注册 task 路由组
	taskGroup := h.Group("/task")
	if err := task.BindRoutes(taskGroup); err != nil {
		log.Fatal("failed to bind task routes:", err)
	}

	// 注册 agent 路由组
	agentGroup := h.Group("/agent")
	if err := agent.BindRoutes(agentGroup); err != nil {
		log.Fatal("failed to bind agent routes:", err)
	}

	// 将根路径重定向到 /agent
	h.GET("/", func(ctx context.Context, c *app.RequestContext) {
		c.Redirect(302, []byte("/agent"))
	})

	// 启动服务器
	h.Spin()
}

// LogMiddleware 记录 HTTP 请求日志。
// 在请求处理前后分别统计时间，输出"方法 路径 状态码 耗时"格式的日志行。
func LogMiddleware() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		path := string(c.Request.URI().Path())
		method := string(c.Request.Method())

		// 处理请求
		c.Next(ctx)

		// 记录请求信息
		latency := time.Since(start)
		statusCode := c.Response.StatusCode()
		log.Printf("[HTTP] %s %s %d %v\n", method, path, statusCode, latency)
	}
}
