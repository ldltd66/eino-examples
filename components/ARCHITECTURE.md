# Components 组件架构

## 1. Components 是什么

`components` 是 Eino 框架的核心模块，提供构建 LLM 应用所需的基础组件。在 Eino 的组件体系中，每个组件都实现了统一的标准接口，可以像积木一样被 **Chain**（线性编排）或 **Graph**（有向无环图编排）自由组合，构建出复杂的 AI 应用。

本目录中的代码全部是 **可复用的组件实现**（非独立的 `main` 程序），它们演示了如何实现、扩展和包装 Eino 的各类组件：

```
┌─────────────────────────────────────────────────────────┐
│                    Eino 应用编排                        │
│          compose.Chain / compose.Graph / Workflow       │
└─────────────────────────────────────────────────────────┘
        │           │           │           │
        ▼           ▼           ▼           ▼
   ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐
   │ Model   │ │Retriever│ │  Tool   │ │Document │
   │ 聊天模型 │ │ 检索器   │ │ 工具    │ │ 文档处理 │
   └─────────┘ └─────────┘ └─────────┘ └─────────┘
        │           │           │           │
        └───────────┴─────┬─────┴───────────┘
                          ▼
                ┌───────────────────┐
                │ Lambda / Prompt   │
                │ 辅助组件           │
                └───────────────────┘
```

## 2. 目录结构

```
components/
├── model/                        # 模型组件
│   ├── abtest/                   # A/B 测试路由器
│   │   ├── ab_router.go          # ABRouterChatModel 实现
│   │   └── example/              # OpenAI vs Ollama 路由示例
│   └── httptransport/            # cURL 风格 HTTP 传输日志
│       ├── curlrt.go             # CurlRT（http.RoundTripper）
│       └── example/
│           ├── invoke/           # 同步调用日志示例
│           └── stream/           # 流式调用日志示例
├── retriever/                    # 检索器组件
│   ├── multiquery/               # 多查询检索器
│   │   └── main.go
│   └── router/                   # 检索路由器
│       └── main.go
├── tool/                         # 工具组件
│   ├── jsonschema/               # JSON Schema 转 ToolInfo
│   │   └── main.go
│   ├── mcptool/                  # MCP（Model Context Protocol）工具
│   │   └── callresulthandler/    # 工具调用结果后处理
│   │       └── main.go
│   └── middlewares/              # 工具中间件
│       ├── errorremover/         # 错误转成功消息
│       └── jsonfix/              # LLM JSON 输出修复
├── document/                     # 文档组件
│   └── parser/                   # 文档解析器
│       ├── customparser/         # 自定义解析器模板
│       ├── extparser/            # 按扩展名路由的解析器
│       └── textparser/           # 纯文本解析器
├── prompt/                       # 提示词组件
│   └── chat_prompt/              # 聊天消息模板
│       └── chat_prompt.go
└── lambda/                       # Lambda 函数组件
    └── lambda.go
```

## 3. 组件介绍

### 3.1 Model — 聊天模型

模型组件负责与大语言模型交互，核心接口为 `model.BaseChatModel`，提供 `Generate`（同步生成）与 `Stream`（流式生成）两种调用方式。`model.ToolCallingChatModel` 扩展接口额外支持 `WithTools` 配置工具。

#### A/B 测试路由（`abtest/`）

`ABRouterChatModel`（`model/abtest/ab_router.go`）实现 `model.ToolCallingChatModel` 接口，通过用户提供的 `ModelRouter` 函数在 **运行时** 动态选择底层模型：

- **动态路由**：`ModelRouter` 返回 `(modelName, BaseChatModel)`，根据输入消息内容决定调用哪个模型
- **工具懒加载**：通过 `WithTools` 配置工具信息，仅当选中的模型支持工具调用时自动应用
- **回调管理**：使用选中的模型名触发 `OnStart/OnEnd/OnError` 回调，`IsCallbacksEnabled()` 返回 `true` 避免框架重复触发
- **流式支持**：同步 `Generate` 与流式 `Stream` 双模式，流式输出逐块包装回调

#### HTTP 传输日志（`httptransport/`）

`CurlRT`（`model/httptransport/curlrt.go`）实现 `http.RoundTripper`，为基于 HTTP 的 ChatModel 客户端提供 cURL 风格的请求/响应日志：

- **两种日志接口**：简单 `Logger` 与上下文感知 `CtxLogger`（`IDCtxLogger` 可从 context 提取 `log_id` 做请求追踪）
- **安全遮蔽**：`WithPrintAuth(false)` 遮蔽 Authorization 头，`WithMaskHeaders` 遮蔽自定义敏感头，`WithMaskFunc` 自定义遮蔽函数
- **流式日志**：`WithStreamLogging(true)` 对 SSE / NDJSON 流式响应逐块记录，不破坏流
- **防日志伪造**：`sanitizeLogValue` 移除换行符，防止注入攻击

用法：创建带 `CurlRT` 的 `http.Client`，通过 `HTTPClient` 注入 `openai.NewChatModel`，即可在调用模型时自动输出 cURL 格式的日志。

### 3.2 Retriever — 检索器

检索器组件负责从知识库 / 向量数据库检索相关内容，核心接口为 `retriever.Retriever`，提供 `Retrieve(ctx, query)` 方法。示例基于火山引擎 VikingDB，展示了 Eino 的 `flow/retriever` 两个增强检索器。

#### 多查询检索（`multiquery/`）

`multiquery.NewRetriever` 将单一查询改写为多个变体并行检索，提高召回率与多样性：

- `RewriteHandler`：查询改写函数（示例用 OpenAI LLM 生成 3 个改写查询）
- `MaxQueriesNum`：改写查询数量上限
- `OrigRetriever`：底层原始检索器，对每个变体分别执行
- `FusionFunc`：结果融合函数，`nil` 时默认按文档 ID 去重

#### 路由检索（`router/`）

`router.NewRetriever` 根据查询内容将请求路由到一个或多个检索器，再融合结果：

- `Retrievers`：注册多个命名检索器（`map[string]retriever.Retriever`）
- `Router`：路由函数，根据查询内容返回要调用的检索器名称列表
- `FusionFunc`：结果融合函数，`nil` 时默认使用 RRF（Reciprocal Rank Fusion，倒数排名融合）算法

### 3.3 Tool — 工具

工具组件让 LLM 能调用外部能力。**工具描述**以 `schema.ToolInfo`（名称、描述、参数定义）形式喂给模型，**工具执行**由 `compose.NewToolNode` 完成。

#### JSON Schema（`jsonschema/`）

演示将 JSON Schema 规范转换为 Eino 工具参数定义 — `schema.NewParamsOneOfByJSONSchema`。适合直接从 OpenAPI / Swagger 接口定义生成工具，把 HTTP 接口便捷地包装为 Eino 工具。

#### MCP 工具（`mcptool/`）

演示 MCP（Model Context Protocol）服务器工具的使用，核心是 `officialmcp.GetTools` 及自定义结果处理：

- `ToolCallResultHandler`：工具调用完成后的后处理回调，可裁剪过长内容节省 Token，或将错误结果转换为错误信息

#### 工具中间件（`middlewares/`）

`compose.ToolMiddleware` 包含 `Invokable`（非流式）与 `Streamable`（流式）两端点，包装真实的工具执行函数：

- **errorremover**：捕获工具调用错误，格式化为 `Failed to call tool 'xxx'...` 描述性消息并以**成功输出**返回，提供降级响应（`InterruptRerunError` 特殊重试错误除外）
- **jsonfix**：在工具执行前修复 LLM 产生的格式异常 JSON 参数，按策略依次执行：合法性快速检查 → 隔离首个 `{...}` 区域 → 清理 LLM 标记 → 补全括号 → `jsonrepair` 兜底修复

### 3.4 Document — 文档处理

文档组件用于将原始输入（文件、文本）解析为 `schema.Document` 结构，核心接口为 `parser.Parser` 的 `Parse(ctx, reader, opts...)`。

- **customparser**：自定义解析器实现模板，演示 `parser.WrapImplSpecificOptFn` 封装自定义选项、`parser.GetCommonOptions` 提取框架通用选项、`parser.GetImplSpecificOptions` 合并实现特定选项
- **textparser**：`parser.TextParser`，最简单的解析器，将 `io.Reader` 内容直接读入 Document
- **extparser**：`parser.NewExtParser` 按文件扩展名自动路由到对应解析器（`.html` → HTML 解析器、`.pdf` → PDF 解析器），`FallbackParser` 兜底未知格式，需通过 `parser.WithURI` 提供路径、`parser.WithExtraMeta` 附加元数据

### 3.5 Prompt — 提示词模板

`prompt.FromMessages` 构建聊天消息模板（`components/prompt/chat_prompt/chat_prompt.go`），通过 `Format` 结合具体值生成完整消息列表：

- `schema.FString` 格式占位符：`{variable_name}` 语法
- 支持 `SystemMessage` / `UserMessage` / `AssistantMessage` 等多种消息类型
- `MessagesPlaceholder`：插入动态数量的历史消息，第二个参数 `true` 表示可选

### 3.6 Lambda — Lambda 函数

Lambda 是 Eino 中最灵活的组件，可将 **任意函数** 封装为可组合组件嵌入 Chain / Graph。支持四种调用模式：

| 模式 | 输入 | 输出 | 用途 |
|------|------|------|------|
| `Invokable` | 普通值 | 普通值 | 同步处理 |
| `Stream` | 普通值 | StreamReader | 流式输出 |
| `Collect` | StreamReader | 普通值 | 流式输入收集 |
| `Transform` | StreamReader | StreamReader | 流式转换 |

`lambda.go` 展示了完整的创建与使用方式：

- `compose.AnyLambda`：同时提供全部四种模式的完整 Lambda
- `compose.InvokableLambda` / `InvokableLambdaWithOption`：同步 Lambda（后者支持自定义 Option）
- `compose.ToList[T]()`：类型适配，如将 `*schema.Message` 包装为 `[]*schema.Message` 以匹配下游
- `compose.MessageParser`：从消息 `Content` 解析 JSON 并映射为结构体（配合 `schema.NewMessageJSONParser`）
- 嵌入编排：`compose.NewChain.AppendLambda` / `compose.NewGraph.AddLambdaNode`

## 4. 组件接口说明

| 组件 | 核心接口 / 类型 | 关键方法 | 所在代码 |
|------|-----------------|----------|----------|
| Model | `model.BaseChatModel` | `Generate(ctx, msgs, opts...)`、`Stream(ctx, msgs, opts...)` | `abtest/ab_router.go` |
| Model | `model.ToolCallingChatModel` | 继承 BaseChatModel，追加 `WithTools(tools)` | `abtest/ab_router.go` |
| Retriever | `retriever.Retriever` | `Retrieve(ctx, query, opts...)` | `multiquery/`、`router/` |
| Tool | `schema.ToolInfo` | `Name` / `Desc` / `ParamsOneOf` | `jsonschema/main.go` |
| Tool | `compose.ToolMiddleware` | `Invokable(next)`、`Streamable(next)` | `middlewares/*` |
| Document | `parser.Parser` | `Parse(ctx, reader, opts...)` | `document/parser/*` |
| Prompt | `prompt.ChatTemplate` | `Format(ctx, vars)` | `prompt/chat_prompt/` |
| Lambda | `compose.Lambda` | `Invoke` / `Stream` / `Collect` / `Transform` | `lambda/lambda.go` |
| HTTP | `http.RoundTripper` | `RoundTrip(req)` | `model/httptransport/curlrt.go` |

## 5. 组件组合使用示例

Eino 组件价值在于**组合**。以下为本目录代码中体现的几种典型组合方式：

### 5.1 Retriever + Model：多查询检索（`retriever/multiquery`）

```
原始查询
   │
   ▼
OpenAI LLM (查询改写, RewriteHandler)
   │  生成多个变体查询
   ▼
VikingDB Retriever (对每个变体检索, OrigRetriever)
   │
   ▼
FusionFunc (按文档 ID 去重合并)
   │
   ▼
最终检索结果
```

### 5.2 多个 Retriever + 路由：路由检索（`retriever/router`）

```
查询 → Router 函数 → 选择 "1"/"2"/"3" 检索器
                        │
                        ▼ 同时调用多个检索器
                    结果融合 (默认 RRF)
                        │
                        ▼
                   最终检索结果
```

### 5.3 Model + Lambda：类型适配（`lambda/lambda.go`）

LangChain 中模型返回单条消息，下游却期望消息切片，可用 `compose.ToList` 适配：

```go
chain := compose.NewChain[[]*schema.Message, []*schema.Message]()
chain.AppendChatModel(chatModel) // *schema.Message
chain.AppendLambda(compose.ToList[*schema.Message]()) // []*schema.Message
```

### 5.4 Tool + Middleware：工具执行加固（`tool/middlewares`）

在 `ToolsNodeConfig.ToolCallMiddlewares` 中注册中间件，按声明顺序包装工具执行：

```go
conf := &compose.ToolsNodeConfig{
    Tools:                []tool.BaseTool{yourTool},
    ToolCallMiddlewares:  []compose.ToolMiddleware{
        jsonfix.Middleware(),     // 先修复 LLM 输出
        errorremover.Middleware(), // 再吞掉剩余错误
    },
}
```

### 5.5 典型 RAG 全链路组合示意

```
用户输入
   │
   ▼
ChatPrompt (FromMessages + MessagesPlaceholder)
   │
   ▼
Retriever (multiquery / router 增强检索)
   │
   ▼
ChatModel (Generate / Stream)
   │
   ▼
ToolNode + ToolMiddleware (工具执行)
   │
   ▼
Lambda (ToList / MessageParser 类型转换)
   │
   ▼
输出
```

上述所有组件均可通过 `compose.Chain`（顺序）或 `compose.Graph`（分支/并行/循环）组装，配合 `callbacks` 实现全链路的观测与日志追踪（见 `model/abtest/example` 中的回调示例）。

## 6. 参考文档

- Eino 官方文档：https://www.cloudwego.io/zh/docs/eino/
- 工具节点指南：https://www.cloudwego.io/zh/docs/eino/core_modules/components/tools_node_guide/
- Lambda 指南：https://www.cloudwego.io/zh/docs/eino/core_modules/components/lambda_guide/