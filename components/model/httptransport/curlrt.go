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

// Package httptransport provides a configurable cURL-style logging RoundTripper
// for HTTP-based ChatModel clients. It logs the real outbound HTTP request
// (as a cURL command) and the inbound HTTP response. Streaming responses (SSE
// or NDJSON) can be logged chunk-by-chunk without breaking the stream.
//
// Quick usage:
//
//	client := &http.Client{Transport: httptransport.NewCurlRT(
//	    http.DefaultTransport,
//	    httptransport.WithLogger(log.Default()),
//	    // Or pass a context-aware logger to extract request IDs:
//	    httptransport.WithCtxLogger(httptransport.IDCtxLogger{L: log.Default()}),
//	    // Security controls:
//	    httptransport.WithPrintAuth(false),                     // mask Authorization
//	    httptransport.WithMaskHeaders([]string{"X-API-KEY"}),  // mask custom headers
//	    // Streaming controls:
//	    httptransport.WithStreamLogging(true),
//	    httptransport.WithMaxStreamLogBytes(8192),
//	)}
//	cm, _ := openai.NewChatModel(ctx, &openai.ChatModelConfig{ HTTPClient: client, ... })
//
// Notes:
//   - WithCtxLogger is preferred when you carry a request/log ID in context.
//   - WithPrintAuth controls whether the Authorization header is printed.
//   - WithMaskHeaders and WithMaskFunc allow masking arbitrary headers.
//   - When stream logging is enabled, headers are logged once, and chunks are
//     emitted as they are read. With a plain Logger, a capped summary is printed
//     on Close(); with a CtxLogger, each chunk is logged directly.
package httptransport

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"strings"
)

// sanitizeLogValue 清理日志内容中的换行符和回车符，防止日志伪造攻击。
// 通过移除 \n 和 \r 字符，确保日志内容保持在单行内，避免格式混乱。
func sanitizeLogValue(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

// Logger 是一个最小化的 printf 风格日志接口，用于不需要上下文信息的简单日志场景。
// 实现此接口的日志库可以与 CurlRT 配合使用。
type Logger interface{ Printf(string, ...any) }

// CtxLogger 是一个支持上下文感知的日志接口，允许从 HTTP 请求上下文中提取请求 ID 或结构化日志信息。
// 推荐在需要请求追踪的生产环境中使用此接口。
type CtxLogger interface {
	Printf(context.Context, string, ...any)
}

// CurlRT 是一个实现了 http.RoundTripper 接口的日志包装器。
// 它在 HTTP 请求发送前记录 cURL 风格的请求日志，在收到响应后记录响应日志。
// 支持流式响应的逐块日志记录。
type CurlRT struct {
	base              http.RoundTripper           // 底层的 HTTP 传输层实现
	logger            Logger                      // 基础日志记录器
	ctxLogger         CtxLogger                   // 上下文感知的日志记录器
	printAuth         bool                        // 是否打印 Authorization 头的值
	maskHeaders       map[string]struct{}         // 需要遮蔽的头名称集合（小写）
	maskFn            func(string, string) string // 自定义头值遮蔽函数
	streamEnabled     bool                        // 是否启用流式响应日志
	maxStreamLogBytes int                         // 流式日志摘要的最大字节数
	streamCTFilter    func(string) bool           // 流式响应 Content-Type 过滤函数
}

// CurlOption 是函数选项模式的类型，用于配置 CurlRT 的行为。
type CurlOption func(*CurlRT)

// WithLogger 设置一个简单的 printf 风格日志记录器。
// 参数：
//   - l：实现了 Logger 接口的日志实例
func WithLogger(l Logger) CurlOption { return func(c *CurlRT) { c.logger = l } }

// WithCtxLogger 设置一个支持上下文感知的日志记录器。
// 推荐在需要从上下文中提取请求 ID 或进行结构化日志记录时使用。
// 参数：
//   - l：实现了 CtxLogger 接口的日志实例
func WithCtxLogger(l CtxLogger) CurlOption { return func(c *CurlRT) { c.ctxLogger = l } }

// WithPrintAuth 控制是否在日志中打印 Authorization 头的值。
// 安全建议：在生产环境中应设置为 false 以避免泄露认证信息。
// 参数：
//   - b：true 表示打印，false 表示遮蔽
func WithPrintAuth(b bool) CurlOption { return func(c *CurlRT) { c.printAuth = b } }

// WithMaskHeaders 设置需要遮蔽的 HTTP 头名称列表（大小写不敏感）。
// 被遮蔽的头值在日志中会被替换为 "<redacted>"。
// 参数：
//   - names：需要遮蔽的头名称列表
func WithMaskHeaders(names []string) CurlOption {
	return func(c *CurlRT) {
		if c.maskHeaders == nil {
			c.maskHeaders = make(map[string]struct{})
		}
		for _, n := range names {
			c.maskHeaders[strings.ToLower(n)] = struct{}{}
		}
	}
}

// WithMaskFunc 设置自定义的头值遮蔽函数。
// 该函数接收头名称和头值，返回遮蔽后的值。
// 参数：
//   - f：遮蔽函数，参数为头名称和原始头值，返回遮蔽后的值
func WithMaskFunc(f func(name, value string) string) CurlOption {
	return func(c *CurlRT) { c.maskFn = f }
}

// WithStreamLogging 启用或禁用流式响应（SSE/NDJSON）的日志记录。
// 启用后，流式响应的每个数据块都会被记录到日志中。
// 参数：
//   - enabled：true 表示启用，false 表示禁用
func WithStreamLogging(enabled bool) CurlOption { return func(c *CurlRT) { c.streamEnabled = enabled } }

// WithMaxStreamLogBytes 设置使用基础 Logger 时流式日志摘要的最大字节数。
// 当使用 CtxLogger 时，每个块都会直接记录，不受此限制。
// 参数：
//   - n：最大字节数，默认为 8192
func WithMaxStreamLogBytes(n int) CurlOption { return func(c *CurlRT) { c.maxStreamLogBytes = n } }

// WithStreamContentTypeFilter 设置流式响应的 Content-Type 过滤函数。
// 该函数用于判断响应是否为流式响应，决定是否启用流式日志记录。
// 参数：
//   - f：过滤函数，接收 Content-Type 字符串，返回 true 表示是流式响应
func WithStreamContentTypeFilter(f func(ct string) bool) CurlOption {
	return func(c *CurlRT) { c.streamCTFilter = f }
}

// NewCurlRT 创建一个新的 CurlRT 实例。
// 默认配置：
//   - 使用默认的 log.Logger 作为日志记录器
//   - 使用 "<redacted>" 作为默认遮蔽值
//   - 使用自动检测 SSE 和 NDJSON 的 Content-Type 过滤器
//
// 参数：
//   - base：底层的 http.RoundTripper 实现
//   - opts：可选的配置参数
//
// 返回值：
//   - *CurlRT：配置完成的 CurlRT 实例
func NewCurlRT(base http.RoundTripper, opts ...CurlOption) *CurlRT {
	rt := &CurlRT{base: base}
	for _, o := range opts {
		o(rt)
	}
	if rt.logger == nil {
		rt.logger = log.Default()
	}
	if rt.maskFn == nil {
		rt.maskFn = func(_, _ string) string { return "<redacted>" }
	}
	if rt.streamCTFilter == nil {
		rt.streamCTFilter = func(ct string) bool {
			ct = strings.ToLower(ct)
			return strings.Contains(ct, "text/event-stream") || strings.Contains(ct, "application/x-ndjson")
		}
	}
	return rt
}

// RoundTrip 实现 http.RoundTripper 接口，在请求发送前后记录日志。
//
// 执行流程：
//  1. 读取请求体并记录 cURL 风格的请求日志
//  2. 调用底层 RoundTripper 发送请求
//  3. 根据响应类型选择日志策略：
//     - 流式响应：记录响应头，然后包装响应体为 loggingReadCloser 实现逐块日志
//     - 普通响应：读取完整响应体并记录完整日志
func (c *CurlRT) RoundTrip(req *http.Request) (*http.Response, error) {
	var reqBody []byte
	if req.Body != nil {
		reqBody, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
	}
	curl := c.buildCurl(req, reqBody)
	if c.ctxLogger != nil {
		c.ctxLogger.Printf(req.Context(), "[curl request] %s", curl)
	} else {
		c.logger.Printf("[curl request] %s", curl)
	}

	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	ct := resp.Header.Get("Content-Type")
	if c.streamEnabled && c.streamCTFilter(ct) {
		if c.ctxLogger != nil {
			c.ctxLogger.Printf(req.Context(), "[curl response] HTTP/%d.%d %d\n%s\n\n(streaming...)", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode, c.formatHeaders(resp.Header))
		} else {
			c.logger.Printf("[curl response] HTTP/%d.%d %d\n%s\n\n(streaming...)", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode, c.formatHeaders(resp.Header))
		}
		resp.Body = newLoggingReadCloser(resp.Body, req.Context(), c)
		return resp, nil
	}

	var respBody []byte
	if resp.Body != nil {
		respBody, _ = io.ReadAll(resp.Body)
		resp.Body = io.NopCloser(bytes.NewReader(respBody))
	}
	if c.ctxLogger != nil {
		c.ctxLogger.Printf(req.Context(), "[curl response] HTTP/%d.%d %d\n%s\n\n%s", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode, c.formatHeaders(resp.Header), string(respBody))
	} else {
		c.logger.Printf("[curl response] HTTP/%d.%d %d\n%s\n\n%s", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode, c.formatHeaders(resp.Header), string(respBody))
	}
	return resp, nil
}

// mask 根据配置遮蔽敏感的 HTTP 头值。
// 遮蔽规则（按优先级）：
//  1. 如果是 Authorization 头且 printAuth 为 false，返回 "<redacted>"
//  2. 如果头名称在 maskHeaders 集合中，调用 maskFn 进行自定义遮蔽
//  3. 其他情况返回原始值
//
// 参数：
//   - name：HTTP 头名称
//   - value：HTTP 头的原始值
//
// 返回值：
//   - string：遮蔽后的头值
func (c *CurlRT) mask(name, value string) string {
	if strings.EqualFold(name, "Authorization") && !c.printAuth {
		return "<redacted>"
	}
	if _, ok := c.maskHeaders[strings.ToLower(name)]; ok {
		return c.maskFn(name, value)
	}
	return value
}

// buildCurl 将 HTTP 请求构建为 cURL 命令格式的字符串。
// 生成的 cURL 命令包含：请求方法、URL、所有请求头（已遮蔽敏感信息）、请求体。
// 所有值都经过 sanitizeLogValue 处理，防止日志伪造。
//
// 参数：
//   - req：HTTP 请求对象
//   - body：请求体的字节内容
//
// 返回值：
//   - string：cURL 格式的命令字符串
func (c *CurlRT) buildCurl(req *http.Request, body []byte) string {
	var b bytes.Buffer
	b.WriteString("curl -X ")
	b.WriteString(sanitizeLogValue(req.Method))
	b.WriteString(" '")
	b.WriteString(sanitizeLogValue(req.URL.String()))
	b.WriteString("'")
	for k, vs := range req.Header {
		for _, v := range vs {
			v = c.mask(k, v)
			b.WriteString(" -H '")
			b.WriteString(sanitizeLogValue(k))
			b.WriteString(": ")
			b.WriteString(sanitizeLogValue(v))
			b.WriteString("'")
		}
	}
	if len(body) > 0 {
		b.WriteString(" --data '")
		b.WriteString(sanitizeLogValue(string(body)))
		b.WriteString("'")
	}
	return b.String()
}

// formatHeaders 将 HTTP 响应头格式化为可读的字符串格式。
// 每个头占一行，格式为 "Name: Value\n"，敏感头值会被遮蔽。
//
// 参数：
//   - h：HTTP 响应头
//
// 返回值：
//   - string：格式化后的头字符串
func (c *CurlRT) formatHeaders(h http.Header) string {
	var b bytes.Buffer
	for k, vs := range h {
		for _, v := range vs {
			v = c.mask(k, v)
			b.WriteString(sanitizeLogValue(k))
			b.WriteString(": ")
			b.WriteString(sanitizeLogValue(v))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// loggingReadCloser 是一个包装了 io.ReadCloser 的读取器，
// 在读取数据时自动记录流式响应的每个数据块。
// 使用 CtxLogger 时，每个块直接记录；使用 Logger 时，积累摘要在 Close 时输出。
type loggingReadCloser struct {
	rc      io.ReadCloser   // 底层的读取器
	ctx     context.Context // 上下文对象
	l       Logger          // 基础日志记录器
	cl      CtxLogger       // 上下文感知的日志记录器
	cap     int             // 摘要缓冲区的最大容量（字节）
	total   int             // 已记录的总字节数
	summary *bytes.Buffer   // 摘要缓冲区，用于积累流式数据
}

// newLoggingReadCloser 创建一个新的 loggingReadCloser 实例。
// 如果使用基础 Logger，则创建摘要缓冲区用于积累流式数据。
// 如果使用 CtxLogger，则不需要缓冲区，每个块直接记录。
//
// 参数：
//   - rc：底层的 io.ReadCloser
//   - ctx：上下文对象
//   - c：CurlRT 实例，提供日志配置
//
// 返回值：
//   - io.ReadCloser：包装后的读取器
func newLoggingReadCloser(rc io.ReadCloser, ctx context.Context, c *CurlRT) io.ReadCloser {
	var buf *bytes.Buffer
	if c.ctxLogger == nil {
		buf = &bytes.Buffer{}
	}
	ca := c.maxStreamLogBytes
	if ca <= 0 {
		ca = 8192
	}
	return &loggingReadCloser{rc: rc, ctx: ctx, l: c.logger, cl: c.ctxLogger, cap: ca, summary: buf}
}

// Read 实现 io.Reader 接口，在读取流式数据时记录每个数据块。
// 按行分割数据块，确保日志的可读性：
//   - 使用 CtxLogger 时：每个非空行直接通过 CtxLogger 记录
//   - 使用 Logger 时：每个非空行追加到摘要缓冲区，受 cap 限制
func (lrc *loggingReadCloser) Read(p []byte) (int, error) {
	n, err := lrc.rc.Read(p)
	if n > 0 {
		chunk := p[:n]
		lines := bytes.Split(chunk, []byte("\n"))
		for i, line := range lines {
			if i < len(lines)-1 || len(line) > 0 {
				if lrc.cl != nil {
					lrc.cl.Printf(lrc.ctx, "[curl stream chunk] %s", string(line))
				} else {
					remaining := lrc.cap - lrc.total
					if remaining > 0 {
						toWrite := line
						if len(toWrite) > remaining {
							toWrite = toWrite[:remaining]
						}
						lrc.summary.Write(toWrite)
						lrc.summary.WriteByte('\n')
						lrc.total += len(toWrite)
					}
				}
			}
		}
	}
	return n, err
}

// Close 实现 io.Closer 接口。
// 如果使用基础 Logger 且摘要缓冲区有内容，则输出流式日志摘要。
// 然后关闭底层的读取器。
func (lrc *loggingReadCloser) Close() error {
	if lrc.summary != nil && lrc.summary.Len() > 0 {
		lrc.l.Printf("[curl stream summary]\n%s", lrc.summary.String())
	}
	return lrc.rc.Close()
}

// IDCtxLogger 是一个实现了 CtxLogger 接口的结构体。
// 它从上下文中提取 "log_id" 值，并在日志输出中添加请求 ID 前缀。
// 适用于需要请求追踪的场景。
type IDCtxLogger struct{ L Logger }

// Printf 实现 CtxLogger 接口。
// 从上下文中提取 "log_id"，如果存在则在日志格式前添加 [req_id=xxx] 前缀。
// 参数：
//   - ctx：上下文对象，可能包含 "log_id" 值
//   - format：日志格式字符串
//   - args：格式化参数
func (i IDCtxLogger) Printf(ctx context.Context, format string, args ...any) {
	v := ctx.Value("log_id")
	if s, ok := v.(string); ok && s != "" {
		i.L.Printf("[req_id=%s] "+format, append([]any{s}, args...)...)
		return
	}
	i.L.Printf(format, args...)
}
