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
// 本文件为 Ralph Loop 示例预置一个"带缺陷的 URL 短链接服务"初始工程到内存文件系统，
// 作为代理需要迭代修复的目标代码库。
//
// 预置文件清单（/project 目录）：
// - store.go：URL 存储层（含 URL 校验缺失、重复检测缺失、Stats 命中数写死 0 等缺陷）
// - handler.go：HTTP 处理器（含状态码 200/201 错误、未统计命中、错误响应非 JSON 等缺陷）
// - handler_test.go：表驱动测试（测试用例不足 8 个、未覆盖错误响应等缺陷）
// - main.go：服务入口（缺少优雅关闭）
// - README.md：API 文档（缺少错误场景的 curl 示例）
//
// 所有缺陷均以 "BUG:" 注释在源码中标明，代理可通过 grep "BUG:" 定位，
// 修复后需删除对应标记，Ralph Loop 的完成校验器正是检查这些标记是否全部清除。
package main

import (
	"context"
	"log"

	"github.com/cloudwego/eino/adk/filesystem"
)

// seedBuggyProject pre-populates the InMemoryBackend with a URL shortener
// project that has multiple intentional bugs and missing features.
// The Ralph Loop agent must iteratively find and fix all issues.
//
// 中文说明：
// 将内置的 5 个源码文件逐一写入内存文件系统；
// 任何写入失败都会直接终止程序（log.Fatalf）。
//
// 参数：
//   - ctx: 上下文
//   - backend: 内存文件系统后端，写入目标
func seedBuggyProject(ctx context.Context, backend *filesystem.InMemoryBackend) {
	files := map[string]string{
		"/project/store.go":        storeGo,
		"/project/handler.go":      handlerGo,
		"/project/handler_test.go": handlerTestGo,
		"/project/main.go":         mainGo,
		"/project/README.md":       readmeMd,
	}
	for path, content := range files {
		if err := backend.Write(ctx, &filesystem.WriteRequest{
			FilePath: path,
			Content:  content,
		}); err != nil {
			log.Fatalf("seed %s: %v", path, err)
		}
	}
}

// --- Buggy starter files ---
// Each file has intentional bugs listed in the task prompt.

// storeGo 是带缺陷的存储层源码。
// 缺陷点：
// 1. Shorten() 未校验 URL（要求必须含 scheme + host）
// 2. Shorten() 未检查重复 URL
// 3. Stats() 未统计命中数，总是返回固定的 0
const storeGo = `package shortener

import (
    "fmt"
    "math/rand"
    "sync"
)

const codeLen = 6
const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

type URLEntry struct {
    URL  string
    Hits int
}

type URLStore struct {
    mu    sync.RWMutex
    codes map[string]*URLEntry // code -> entry
    urls  map[string]string    // url -> code (reverse index)
}

func NewURLStore() *URLStore {
    return &URLStore{
        codes: make(map[string]*URLEntry),
        urls:  make(map[string]string),
    }
}

// BUG: Does not validate URLs (scheme + host required).
// BUG: Does not check for duplicate URLs.
func (s *URLStore) Shorten(rawURL string) (string, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    code := generateCode()
    s.codes[code] = &URLEntry{URL: rawURL}
    return code, nil
}

func (s *URLStore) Resolve(code string) (string, error) {
    s.mu.RLock()
    defer s.mu.RUnlock()

    entry, ok := s.codes[code]
    if !ok {
        return "", fmt.Errorf("code not found")
    }
    return entry.URL, nil
}

// BUG: Stats always returns 0 hits regardless of actual count.
func (s *URLStore) Stats(code string) (string, int, error) {
    s.mu.RLock()
    defer s.mu.RUnlock()

    entry, ok := s.codes[code]
    if !ok {
        return "", 0, fmt.Errorf("code not found")
    }
    return entry.URL, 0, nil // BUG: hardcoded 0 instead of entry.Hits
}

func generateCode() string {
    b := make([]byte, codeLen)
    for i := range b {
        b[i] = charset[rand.Intn(len(charset))]
    }
    return string(b)
}
`

// handlerGo 是带缺陷的 HTTP 处理器源码。
// 缺陷点：
// 1. POST /shorten 返回 200 而非 201
// 2. GET /:code 未递增命中计数器
// 3. 错误响应为纯文本，应为 JSON {"error":"..."}
const handlerGo = `package shortener

import (
    "encoding/json"
    "fmt"
    "net/http"
    "strings"
)

type Handler struct {
    Store *URLStore
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    switch {
    case r.Method == http.MethodPost && r.URL.Path == "/shorten":
        h.handleShorten(w, r)
    case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/stats/"):
        h.handleStats(w, r)
    case r.Method == http.MethodGet && len(r.URL.Path) > 1:
        h.handleRedirect(w, r)
    default:
        http.NotFound(w, r)
    }
}

// BUG: Returns 200 instead of 201.
func (h *Handler) handleShorten(w http.ResponseWriter, r *http.Request) {
    var req struct {
        URL string ` + "`json:\"url\"`" + `
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        // BUG: Error response is plain text, should be JSON.
        http.Error(w, "invalid request body", http.StatusBadRequest)
        return
    }

    code, err := h.Store.Shorten(req.URL)
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }

    // BUG: Should return 201 Created, not 200 OK.
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]string{
        "short_code": code,
        "short_url":  fmt.Sprintf("http://localhost:8080/%s", code),
    })
}

// BUG: Does not increment the hit counter.
func (h *Handler) handleRedirect(w http.ResponseWriter, r *http.Request) {
    code := strings.TrimPrefix(r.URL.Path, "/")

    url, err := h.Store.Resolve(code)
    if err != nil {
        // BUG: Error response is plain text, should be JSON.
        http.Error(w, "code not found", http.StatusNotFound)
        return
    }

    // BUG: Missing hit counter increment.
    http.Redirect(w, r, url, http.StatusMovedPermanently)
}

func (h *Handler) handleStats(w http.ResponseWriter, r *http.Request) {
    code := strings.TrimPrefix(r.URL.Path, "/stats/")

    url, hits, err := h.Store.Stats(code)
    if err != nil {
        // BUG: Error response is plain text, should be JSON.
        http.Error(w, "code not found", http.StatusNotFound)
        return
    }

    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]interface{}{
        "url":  url,
        "hits": hits,
    })
}
`

// handlerTestGo 是带缺陷的测试源码。
// 缺陷点：
// 1. 仅 3 个测试用例（需至少 8 个）
// 2. 未覆盖错误响应（400、404、409）
const handlerTestGo = `package shortener

import (
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

// BUG: Only 3 test cases. Needs at least 8.
// BUG: Does not test error responses (400, 404, 409).

func TestShortenValid(t *testing.T) {
    store := NewURLStore()
    h := &Handler{Store: store}

    body := strings.NewReader(` + "`" + `{"url":"https://example.com"}` + "`" + `)
    req := httptest.NewRequest(http.MethodPost, "/shorten", body)
    req.Header.Set("Content-Type", "application/json")
    w := httptest.NewRecorder()
    h.ServeHTTP(w, req)

    if w.Code != http.StatusOK { // Note: should check for 201 after fix
        t.Errorf("expected 200, got %d", w.Code)
    }
}

func TestRedirectValid(t *testing.T) {
    store := NewURLStore()
    code, _ := store.Shorten("https://example.com")
    h := &Handler{Store: store}

    req := httptest.NewRequest(http.MethodGet, "/"+code, nil)
    w := httptest.NewRecorder()
    h.ServeHTTP(w, req)

    if w.Code != http.StatusMovedPermanently {
        t.Errorf("expected 301, got %d", w.Code)
    }
}

func TestStatsValid(t *testing.T) {
    store := NewURLStore()
    code, _ := store.Shorten("https://example.com")
    h := &Handler{Store: store}

    req := httptest.NewRequest(http.MethodGet, "/stats/"+code, nil)
    w := httptest.NewRecorder()
    h.ServeHTTP(w, req)

    if w.Code != http.StatusOK {
        t.Errorf("expected 200, got %d", w.Code)
    }
}
`

// mainGo 是带缺陷的服务入口源码。
// 缺陷点：
// 1. 缺少优雅关闭（直接调用 http.ListenAndServe）
const mainGo = `package main

import (
    "fmt"
    "net/http"
    "os"
)

func main() {
    store := shortener.NewURLStore()
    handler := &shortener.Handler{Store: store}

    host := os.Getenv("HOST")
    if host == "" {
        // Keep this generated demo local by default; set HOST explicitly to expose it.
        host = "127.0.0.1"
    }
    fmt.Printf("Server starting on %s:8080\n", host)
    // BUG: No graceful shutdown.
    http.ListenAndServe(host+":8080", handler)
}
`

// readmeMd 是带缺陷的 README 文档。
// 缺陷点：
// 1. 缺少错误场景（400、404、409）的 curl 示例
const readmeMd = "# URL Shortener\n\nA simple URL shortener service.\n\n## API\n\n### POST /shorten\n\nShorten a URL.\n\n```bash\ncurl -X POST http://localhost:8080/shorten -H \"Content-Type: application/json\" -d '{\"url\":\"https://example.com\"}'\n```\n\n### GET /:code\n\nRedirect to the original URL.\n\n### GET /stats/:code\n\nGet stats for a shortened URL.\n\n<!-- BUG: Missing curl examples for error cases -->\n"
