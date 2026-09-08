# QuickStart 架构说明

> 本文档面向希望快速理解 eino-examples 仓库下 `quickstart` 目录整体架构的开发者，覆盖各子目录的作用、关键模块与代码位置，并给出学习路径与环境配置建议。

## 1. QuickStart 概述

`quickstart` 是 [Eino](https://github.com/cloudwego/eino) 框架的快速入门示例集合，包含四个递进层级的子示例，帮助开发者从「最简单的模型调用」逐步进阶到「完整的 RAG 电商级 Agent 应用」：

| 子目录 | 定位 | 复杂度 |
|--------|------|--------|
| `chat/` | 基础聊天 | ★ |
| `chatwitheino/` | 渐进式教程（11 章，ADK） | ★★ |
| `todoagent/` | Todo Agent（工具调用） | ★★ |
| `eino_assistant/` | 完整 RAG 应用 | ★★★ |

四个示例共用同一套 Eino 核心概念：

- **Component（组件）**：ChatModel、ChatTemplate、Retriever、Tool、Document、Embedding 等基础单元
- **compose（编排）**：Graph / Chain / Workflow 三种静态编排方式（见 `eino_assistant/eino/einoagent/orchestration.go`）
- **ADK（Agent Development Kit）**：ChatModelAgent、Runner、TurnLoop、Middleware、Interrupt/Resume 等应用层能力（见 `chatwitheino/`）
- **回调与可观测**：callbacks（CozeLoop、APMPlus、Langfuse）

## 2. 目录结构说明

```
quickstart/
├── ARCHITECTURE.md          # 本文件
├── chat/                    # 基础聊天示例（最早的入门 demo）
├── chatwitheino/            # 渐进式教程：11 章 + 完整 Web Agent（推荐主线）
├── eino_assistant/          # 完整 RAG 应用（图编排 + Redis 向量库 + Web 前端）
└── todoagent/               # Todo Agent（Chain + 工具调用 + 可选链路追踪）
```

## 3. 子目录详解

### 3.1 `chat/` — 基础聊天示例

最精简的入门示例，演示 Eino 的基本对话流程：**模板生成消息 → 创建 LLM → 同步/流式生成**。

| 文件 | 职责 |
|------|------|
| `main.go` | 入口，串联模板、模型创建、同步生成与流式生成 |
| `template.go` | 使用 `prompt.FromMessages` 定义 ChatTemplate（系统消息 + 对话历史占位符 + 用户消息） |
| `openai.go` / `ollama.go` | 通过环境变量创建 OpenAI 兼容或 Ollama 本地模型 |
| `generate.go` | 封装 `llm.Generate`（同步）与 `llm.Stream`（流式） |
| `stream.go` | 消费 `StreamReader`，逐块打印流式输出直到 `io.EOF` |

核心代码位置：
- ChatTemplate：`chat/template.go:36`
- 同步/流式生成：`chat/generate.go:33`
- 模型创建：`chat/openai.go:35`

**关键点**：通过 `EINO_CHAT_PROVIDER` 环境变量切换 OpenAI / Ollama，默认 OpenAI。

### 3.2 `chatwitheino/` — 渐进式教程（11 章）

以「ChatWithEino」学习型 Agent 为载体，从 Console 逐步构建到完整 Web 应用，最终交付一个**可扩展的端到端 Agent 应用骨架**。这是四个示例中最完整、最推荐阅读的教程。

#### 11 章学习路线（`cmd/ch01` ~ `cmd/ch11` + `docs/`）

| 章节 | 主题 | 运行入口 |
|------|------|----------|
| 第一章 | ChatModel 与 AgenticMessage（Console） | `go run ./cmd/ch01 -- "问题"` |
| 第二章 | Agent 与 Runner（Console 多轮） | `go run ./cmd/ch02` |
| 第三章 | Memory 与 Session（JSONL 持久化） | `go run ./cmd/ch03 --session <id>` |
| 第四章 | Tool 与文件系统访问（LocalBackend） | `go run ./cmd/ch04` |
| 第五章 | Middleware（中间件模式 + 重试） | `go run ./cmd/ch05` |
| 第六章 | Callback 与 Trace（CozeLoop 可观测） | `go run ./cmd/ch06` |
| 第七章 | Interrupt/Resume（人工审批中断） | `go run ./cmd/ch07` |
| 第八章 | Graph Tool / RAG（`answer_from_document` 工具） | `go run ./cmd/ch08` |
| 第九章 | Skill（技能文档按需加载） | `go run ./cmd/ch09` |
| 第十章 | A2UI 协议 + Web 版（基于 Runner） | `go run ./cmd/ch10` |
| 第十一章 | TurnLoop — 抢占、中止与多轮生命周期 | `go run .`（主入口） |

> 注：第十一章没有独立的 `ch11/main.go`，其入口即根目录 `main.go`（TurnLoop 版），教程正文见 `docs/ch11_turnloop.md`。

#### 根目录结构

```
chatwitheino/
├── main.go                # 第十一章：TurnLoop 版 Web 服务入口（构建 Agent + 启动 Server）
├── agent.go               # 通用 Agent 构建逻辑（deep.NewTyped + 审批/安全/Skill 中间件）
├── cmd/ch01 ~ ch11        # 每章一个独立可执行程序
├── docs/                  # ch01 ~ ch11 教程文档 + README 总览
├── a2ui/                  # A2UI 协议子集：types.go（消息模型）、streamer.go（事件流 → UI 组件）
├── chatmodel/             # 模型工厂：MODEL_TYPE 切换 OpenAI/Ark，M 泛型切换(Agentic)Message
├── helpers/               # eventloop.go（事件消费/打印）、middleware.go（安全工具中间件）、retry.go
├── mem/                   # 基于 JSONL 文件的会话持久化存储
├── msgops/                # 消息类型抽象：Message/AgenticMessage 切换、序列化、角色判定
├── rag/                   # RAG 工具：compose.Workflow（load→chunk→score→filter→answer）
├── server/                # TurnLoop HTTP 服务：会话管理、SSE 流式、审批恢复、上传、抢占/中止
├── static/                # Web 前端（index.html）
├── scripts/               # sync_eino_ext_skills.go：同步 eino-ext 技能文档
└── smoketest/             # 冒烟测试入口
```

#### 核心模块分工

- **`msgops/`**：贯穿全项目的消息层。通过 `MESSAGE_KIND` 环境变量在 `*schema.Message`（传统 ChatCompletion）与 `*schema.AgenticMessage`（Responses API）之间切换，并提供 `Kind` 判定、构造、序列化等工具（`msgops/kind.go:31`）。
- **`chatmodel/`**：按 `MODEL_TYPE`（openai/ark）与消息类型创建模型，支持 AgenticModel（3 分钟超时、推理块能力）（`chatmodel/model.go:42`）。
- **`helpers/`**：提供 Console 事件流的 `PrintAndCollect`、`SafeToolMiddleware`（把工具错误转成可读消息，避免管线中断）、模型 429 重试封装。
- **`mem/`**：JSONL 会话存储，每个会话一个 `.jsonl` 文件（首行是 header），支持创建/加载/追加/删除/列表（`mem/store.go:141`）。
- **`rag/`**：`answer_from_document` 工具。用 `compose.Workflow` 实现「读取文件 → 分块(800字符) → BatchNode 并行评分 → top-k 过滤 → 合成带引用答案」，并通过 `graphtool` 编译成可中断/恢复的工具（`rag/rag.go:104`）。
- **`a2ui/`**：把 Agent 事件流转换为 A2UI JSONL 组件协议（beginRendering / surfaceUpdate / dataModelUpdate），支持流式文本、工具 chip、审批卡片三种 UI 形态，经 SSE 推送到前端（`a2ui/streamer.go:58`）。A2UI 属于业务层 UI 协议，并非 Eino 框架一部分。
- **`server/`**：第十一章的 TurnLoop 服务端。`TurnLoop` 是多轮常驻循环，`GenInput`/`OnAgentEvents`/`GenResume` 回调与 HTTP 处理器通过 channel 桥接，实现：新消息**抢占**（Preempt）、一键**中止**（Abort）、审批**恢复**（Resume）、检查点存储封装（tombstone 删除标记）（`server/server.go:295` 起）。

**最终产品闭环**：Runner/TurnLoop 驱动执行 → Tool(文件系统/RAG/Skill) 扩展能力 → Middleware 承载重试/审批/安全 → interrupt/resume + checkpoint 支撑人机协作 → A2UI 把事件流渲染成可增量更新的 UI。

### 3.3 `eino_assistant/` — 完整 RAG 应用

一个可直接运行的「Eino 文档助手」：用预定义好的 Graph JSON 视觉化编排构建 RAG 问答 Agent，通过 Redis Stack 向量库检索，Hertz 提供 Web 服务。配套文档见官方[《eino 实践教程》](https://www.cloudwego.io/zh/docs/eino/overview/bytedance_eino_practice/)。

```
eino_assistant/
├── cmd/
│   ├── einoagent/             # Web 服务入口（Hertz），注册 /agent、/task 两组路由
│   │   ├── agent/             # Agent 侧：Agent 构建 + HTTP 层（SSE 聊天/日志/历史）
│   │   │   └── web/           # 内嵌 Web 前端（index.html/js/css）
│   │   └── task/              # 任务管理子服务（tasks.jsonl 持久化）
│   ├── einoagentcli/          # 命令行客户端
│   └── knowledgeindexing/     # 知识索引工具：把 Markdown 文档向量化写入 Redis
│       └── eino-docs/         # 示例文档语料
├── eino/
│   ├── eino_agent.json        # Agent 图的视觉化定义（Node/Edge）
│   ├── knowledge_indexing.json
│   ├── einoagent/             # 问答图：Lambda/ChatTemplate/ReAct/RedisRetriever
│   └── knowledgeindexing/     # 索引图：FileLoader→Splitter→Indexer
├── pkg/
│   ├── env/                   # 环境变量校验
│   ├── mem/                   # 会话记忆（内存 + 持久化）
│   ├── redis/                 # Redis 向量检索客户端
│   └── tool/                  # Agent 工具集：einotool（生成 Eino 项目模板）、gitclone、open、task
├── docker-compose.yml         # 启动 Redis Stack（6379 数据 + 8001 RedisInsight）
├── Dockerfile                 # 容器化部署
├── go.mod / go.sum
├── README.md                  # 启动说明
└── .env                       # 环境变量样例（ARK 模型 / APMPlus / Langfuse）
```

#### 两条流水线

**知识索引（离线）** —— `cmd/knowledgeindexing/main.go`：
```
FileLoader → MarkdownSplitter → RedisIndexer（向量写入 Redis，FT.CREATE 建索引）
```
图形定义：`eino/knowledgeindexing/orchestration.go:34`。输入 `document.Source`，输出文档块 ID 列表，使用 `AnyPredecessor` 触发模式。

**在线问答** —— `eino/einoagent/orchestration.go:37`：
```
START ─┬→ InputToQuery ──→ RedisRetriever ─┐
       │                                    ├→ ChatTemplate ─→ ReactAgent ─→ END
       └→ InputToHistory ───────────────────┘
```
- 将用户问题拆成两条路径：一条提取纯查询词做**向量检索**获取相关文档；一条携带问题、历史对话与时间戳进入 **ChatTemplate**（`AllPredecessor` 等待两路完成）
- 最终交给带工具能力的 **ReAct Agent** 生成回答，工具包括：DuckDuckGo 搜索、eino 文档助手工具（查询示例仓库/github/doc 地址、`init_template` 生成项目骨架）等
- 可观测：APMPlus / Langfuse 自动集成；`devops.Init` 可开启 Eino 可视化调试

#### 模型与存储

- 模型：火山方舟（Ark）ChatModel + Embedding，环境变量 `ARK_CHAT_MODEL` / `ARK_EMBEDDING_MODEL` / `ARK_API_KEY`
- 向量数据库：Redis Stack（`docker-compose.yml` 一键启动），`RETRIEVER` 与 `INDEXER` 均通过 `pkg/redis` 封装

### 3.4 `todoagent/` — Todo Agent

单文件完整示例，演示如何用 Eino 构建「具备工具调用能力的 Agent」：Chain 编排 ChatModel → ToolNode，实现 Todo 的增/改/查，并集成 DuckDuckGo 搜索（`todoagent/main.go:132`）。

**三种工具创建方式（本章核心知识点）**：

| 方式 | API | 示例 |
|------|-----|------|
| 手动定义参数 | `utils.NewTool(info, fn)` | `getAddTodoTool()`（`main.go:165`） |
| 函数签名自动推断 | `utils.InferTool(name, desc, fn)` | `update_todo`（`main.go:253`） |
| 实现 `InvokableTool` 接口 | 结构体实现 `Info` + `InvokableRun` | `ListTodoTool`（`main.go:191`） |

执行链路：
```
消息列表 → ChatModel(BindTools 后返回工具调用指令) → compose.NewToolNode 执行工具 → 返回消息
```
`Chain` 通过 `compose.NewChain[[]*schema.Message, []*schema.Message]` 依次 Append ChatModel 与 ToolsNode，`Compile` 成可运行对象（`main.go:132`）。可选集成 CozeLoop（`COZELOOP_API_TOKEN` / `COZELOOP_WORKSPACE_ID`）进行链路追踪。

## 4. 学习路径建议

| 阶段 | 目标 | 推荐路径 |
|------|------|----------|
| ① 零基础入门 | 理解组件与一次调用 | 跑通 `chat/`，读 `template.go` / `generate.go` |
| ② 系统学习 ADK | 掌握 Agent 应用全能力 | 按顺序阅读 `chatwitheino/docs/README.md` 与第 1~11 章，逐章 `go run ./cmd/chNN` |
| ③ 实战编排 | RAG + 图编排 + 工具 | 阅读 `chatwitheino/rag/` 的 Workflow 设计，再部署运行 `eino_assistant/` |
| ④ 工具工程化 | 工具定义方式 | 精读 `todoagent/`（三种工具创建方式对比） |
| ⑤ 生产化选题 | 可观测 / 人机协作 / 多轮生命周期 | `chatwitheino` 第 6、7、9、11 章 |

> 推荐主线：`chat/` → `chatwitheino` 第 1~11 章 → `todoagent/` → `eino_assistant/`。

## 5. 环境配置说明

### 5.1 通用前提

- Go 1.22+，已克隆 `eino-examples` 仓库
- 配置至少一种可用的 LLM：OpenAI（或任意 OpenAI 兼容端点）或火山方舟（Ark）

### 5.2 各示例环境变量汇总

| 示例 | 必填环境变量 | 可选环境变量 |
|------|--------------|--------------|
| `chat/` | `OPENAI_API_KEY` + `OPENAI_MODEL_NAME`（默认） | `OPENAI_BASE_URL`、`EINO_CHAT_PROVIDER=ollama`（连本地 `localhost:11434`） |
| `chatwitheino/` | `OPENAI_API_KEY` + `OPENAI_MODEL`（默认）或 `ARK_API_KEY` + `ARK_MODEL` | `MODEL_TYPE=ark`、`MESSAGE_KIND=message\|agentic`（默认 agentic）、`OPENAI_BASE_URL`、`OPENAI_BY_AZURE`、`COZELOOP_API_TOKEN`、`COZELOOP_WORKSPACE_ID`、`EINO_EXT_SKILLS_DIR`、`PROJECT_ROOT`、`EXAMPLES_DIR`、`WORKSPACE_DIR`、`HOST`、`PORT`、`SESSION_DIR[_AGENTIC]` |
| `eino_assistant/` | `ARK_CHAT_MODEL`、`ARK_EMBEDDING_MODEL`、`ARK_API_KEY` | `APMPLUS_APP_KEY`、`APMPLUS_REGION`、`LANGFUSE_PUBLIC_KEY`、`LANGFUSE_SECRET_KEY`、`REDIS_ADDR`、`HOST`、`PORT`、`EINO_DEBUG=false` |
| `todoagent/` | `OPENAI_API_KEY` + `OPENAI_MODEL_NAME` | `OPENAI_BASE_URL`、`COZELOOP_API_TOKEN`、`COZELOOP_WORKSPACE_ID` |

### 5.3 典型启动命令

```bash
# chat/
cd quickstart/chat && go run .

# chatwitheino — 第一章（Console）
export MODEL_TYPE=openai OPENAI_API_KEY=... OPENAI_MODEL=gpt-4.1-mini
go run ./cmd/ch01 -- "用一句话解释 Eino 的 Component 设计解决了什么问题？"

# chatwitheino — 第十一章（Web/TurnLoop）
cd quickstart/chatwitheino && go run .

# chatwitheino — 启用 skills（第九章，可选）
go run ./scripts/sync_eino_ext_skills.go -src /path/to/eino-ext -dest ./skills/eino-ext -clean
EINO_EXT_SKILLS_DIR="$(pwd)/skills/eino-ext" go run .

# eino_assistant — 先起 Redis 向量库，再启动服务
cd quickstart/eino_assistant
docker-compose up -d                              # Redis Stack (6379 + 8001)
export ARK_API_KEY=... ARK_CHAT_MODEL=... ARK_EMBEDDING_MODEL=...
go run cmd/knowledgeindexing/main.go              # 可选：构建知识索引
go run cmd/einoagent/main.go                       # 访问 http://127.0.0.1:8080/

# todoagent/
cd quickstart/todoagent && go run .
```

### 5.4 安全提示

- 除 `chat/` 外，各 Web 示例默认均**仅监听 `127.0.0.1`** 且未做鉴权，切勿直接暴露公网；需对外服务时应显式设置 `HOST` 并自行配置认证与网络隔离。
- `.env` / `data/` 等目录中的密钥、会话与索引数据不应提交到版本库（参考各目录的 `.gitignore`）。