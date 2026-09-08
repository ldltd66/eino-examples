# Eino Flow Agent 架构说明

本文档说明 `eino-examples/flow` 目录下各类 Flow Agent 的整体架构、实现原理与协作模式。
所有示例均基于 [CloudWeGo Eino](https://github.com/cloudwego/eino) 框架，使用 Go 编写。

---

## 1. Flow 是什么，与 ADK 的关系

### Flow

`flow/agent` 是 Eino 框架提供的 **Agent 流程（Flow）层**。它并不从零实现一个 Agent，而是基于
`compose`（图编排）、`components`（模型 / 工具 / 记忆等组件）等底层能力，**预置了一组常用的
Agent 编排模式**（如 ReAct、Host-Specialist、Plan-Execute 等），让开发者可以组合出复杂应用。

在 Eino 的分层中：

```text
应用层（示例）          flow/agent 目录
编排层（Flow）           ReAct / MultiAgent / Manus / Deer-Go
组件层（Components）     ChatModel、Tool、Memory、Prompt、Template ...
核心层（Core）           compose（图）、callbacks（回调）、schema（消息模型）...
```

核心概念：

| 概念 | 说明 |
|------|------|
| `compose.Graph` | 图编排引擎，节点（模型、工具、Lambda）+ 边 + 分支构成的执行流 |
| `schema.Message` | 消息模型（System / User / Assistant / Tool） |
| State | 图运行时全局/本地状态，跨节点与迭代持久存在 |
| callback | 观测回调，用于链路追踪（CozeLoop / Langfuse）与中间过程打印 |

### 与 ADK 的关系

仓库根目录同时存在 `adk/` 与 `flow/` 两个目录，二者**是平行的两套示例体系**，面向不同的抽象层次：

- **`adk/`（Agent Development Kit）**：Eino 提供的一站式 **Agent 开发套件**，封装了
  `Agent`、运行时、工具注册、状态管理等高层 API，开发者通过配置即可快速构建 Agent，
  更强调"开箱即用"。
- **`flow/agent`（Flow Agent）**：更偏 **底层流程编排**，直接使用 `compose` 手工搭建
  Agent 图，把模型、工具、记忆、分支逻辑显式地串联起来，更强调"理解与编排"。

两者最终都基于 Eino 的 `compose` / `components` 核心能力。`flow` 适合需要精细控制
Agent 内部执行流（如自定义分支、人机中断、多 Agent 手递手流转）的场景，`adk` 适合
以更少的样板代码快速搭建 Agent 的场景。对同一需求往往可以分别用两套方式实现。

---

## 2. 目录结构说明

```text
flow/
└── agent/
    ├── react/                              # ReAct Agent（Reasoning + Acting）
    │   ├── react.go                        # 餐厅推荐助手完整示例（ARK 模型 + 双工具 + 流式）
    │   ├── tools/                          # 餐厅 / 菜品查询工具（内存假数据库）
    │   ├── agentic/                        # 基于 AgenticMessage / AgenticModel 体系的 ReAct
    │   ├── memory_example/                 # 为 ReAct 增加多轮持久化记忆（InMemory / Redis）
    │   ├── dynamic_option_example/         # ReAct 运行期动态修改模型参数
    │   └── unknown_tool_handler_example/   # 处理模型"幻觉"调用未注册工具
    │
    ├── multiagent/                         # 多 Agent 协作模式
    │   ├── host/journal/                   # Host-Specialists：日记助手（主持人 + 三个专家）
    │   └── plan_execute/                   # Plan-Execute-Reviser：主题乐园行程规划
    │
    ├── manus/                              # Manus 全能型 Agent（浏览器 + 命令行 + 人机协同）
    │
    └── deer-go/                            # Deer-Go 研究团队（借鉴 bytedance/deer-flow）
        ├── biz/
        │   ├── consts/                     # Agent 节点名称等常量
        │   ├── eino/                       # 各 Agent 子图 + 总图 Builder
        │   ├── handler/                    # HTTP 服务层（deer.go）
        │   ├── infra/                      # LLM、MCP、模板、日志、埋点等基础设施
        │   ├── mcps/python/                # Python MCP server（代码执行）
        │   ├── model/                      # 领域状态 State / CheckPoint
        │   ├── prompts/                    # 各 Agent 的 System Prompt（.md 模板）
        │   └── util/
        ├── conf/                           # 配置文件
        ├── main.go / router.go             # 服务入口与路由
        └── README.md
```

---

## 3. ReAct Agent 的实现原理和流程

### 原理

**ReAct（Reasoning + Acting）** 是最经典的 Agent 架构：让大模型**交替进行"思考"与"行动"**——
模型分析输入并决定调用哪些工具，工具执行返回结果后，模型根据结果继续推理，直到不再需要调用
工具而给出最终答案。

### 标准实现（`react.go` 餐厅推荐助手）

```mermaid
flowchart TD
    START([用户输入 + 系统提示词])
    START --> MODEL[ChatModel<br/>ARK 工具调用模型]
    MODEL --> BRANCH{流式首块<br/>是否含工具调用?}
    BRANCH -- 是 --> TOOLS[ToolsNode<br/>执行工具]
    TOOLS --> MODEL
    BRANCH -- 否 --> ENDX([输出最终答案 / END])
```

核心代码（`flow/agent/react/react.go`）：

```go
rAgent, err := react.NewAgent(ctx, &react.AgentConfig{
    ToolCallingModel: arkModel,                 // 具备工具调用能力的大模型
    ToolsConfig: compose.ToolsNodeConfig{
        Tools: []tool.BaseTool{restaurantTool, dishTool},
    },
})
```

- **模型**：`ark.ChatModel`（火山方舟），负责推理与生成工具调用。
- **工具**：`query_restaurants`（查餐厅）、`query_dishes`（查菜品），实现
  `tool.InvokableTool` 接口（`Info` 描述工具、`InvokableRun` 执行）。
- **人设**：通过输入 `System` 消息定义 Agent 的行为方式。
- **流式输出**：`rAgent.Stream(...)` 逐 token 打印模型推理过程；`LoggerCallback`
  观测每个节点输入/输出，可选接入 **CozeLoop** 链路追踪。
- **循环控制**：默认 `MaxStep` 限制最大迭代步数，防止无限循环；可通过自定义
  `StreamToolCallChecker` 适配"首轮不返回工具调用"的模型（如 Claude / Doubao）。

### 扩展用法（`react/` 子目录）

#### agentic（`agentic/`）

手写 ReAct 图（`react.go`），完全使用 **AgenticMessage / AgenticModel** 体系：

- 模型层使用 `agenticark`（火山方舟 Responses API），并开启**服务端工具** `web_search`；
- 图结构：`START -> agentic_model -> 分支(有工具调用 -> tools -> [直接返回 | 回模型]；无 -> END)`；
- 支持 **ReturnDirectly 机制**：命中 `ToolReturnDirectly` 集合的工具后直接终止，不再让模型解释。

```mermaid
flowchart TD
    START --> M[agentic_model]
    M --> BR{有工具调用?}
    BR -- 是 --> T[tools]
    T --> RD{命中<br/>ReturnDirectly?}
    RD -- 是 --> D[direct_return] --> ENDX([END])
    RD -- 否 --> M
    BR -- 否 --> ENDX
```

#### memory_example（记忆）

通过 `react.WithMessageFuture()` 获取每轮产生的完整消息流：

1. 每轮结束后将"历史 + 本轮新消息"序列化保存到 `MemoryStore`；
2. 新一轮开始前先从 `MemoryStore` 恢复历史，再拼接用户新输入；
3. 提供 `memory.InMemoryStore`（内存）与 `memory.RedisStore`（Redis）两种实现，
   并支持按关键词 `Query` 检索历史消息。

另用 `errorremover.Middleware()` 中间件自动移除"工具调用出错"的消息。

#### dynamic_option_example（动态参数）

将 ReAct Agent 作为**子图**嵌入父图，父图通过 `WithGenLocalState` 维护跨迭代共享的
`dynamic.State`；用 `dynamic.ChatModel` 包装真实模型，每次 `Generate()` 前由
`GetOptionFunc` 根据当前迭代次数动态生成模型参数：

- 第 0 次迭代：开启思考模式、允许调用工具；
- 从第 1 次迭代起：关闭思考模式、`tool_choice=forbidden` 禁止调用工具，强制直接给最终答案。

#### unknown_tool_handler_example（未知工具）

当模型调用了**未注册的工具**（幻觉工具）时，`ToolsConfig.UnknownToolsHandler` 会被触发，
向模型返回引导信息使其改用正确工具名重试，而不是让 Agent 直接失败。

---

## 4. Multi-Agent 协作模式

### 4.1 Host-Specialists（主持人-专家）—— `multiagent/host/journal`

实现一个"个人日记助手"。**宿主（Host）** 负责理解用户意图并路由任务，**专家（Specialist）**
分工协作，任务通过 **HandOff（交接）** 流转。

三个专家：

| Specialist | 职责 | 实现 |
|------------|------|------|
| `write_journal` | 把用户输入改写成一句日记并追加到当天日记文件 | Chain（提示词 -> 模型 -> 追加写入） |
| `view_journal_content` | 流式返回当天日记内容 | Streamable（逐行输出文件） |
| `answer_with_journal` | 加载当天日记，让模型基于日记回答问题 | Graph（并行加载日记 / 抽取问题 -> 模板 -> 模型） |

```mermaid
flowchart TD
    U[用户输入] --> H[Host<br/>工具调用模型]
    H --> |OnHandOff 交接| W[write_journal<br/>写日记专家]
    H --> |交接| R[view_journal_content<br/>读日记专家]
    H --> |交接| A[answer_with_journal<br/>基于日记回答专家]
    W --> H
    R --> H
    A --> H
    H --> OUT([最终回答])
```

代码要点（`host/journal/main.go`）：

```go
hostMA, err := host.NewMultiAgent(ctx, &host.MultiAgentConfig{
    Host: *h,
    Specialists: []*host.Specialist{ writer, reader, answerer },
})
out, err := hostMA.Stream(ctx, []*schema.Message{msg}, host.WithAgentCallbacks(cb))
```

实现细节：

- **Host**（`host.go`）：配置 `ToolCallingModel`（OpenAI）与 `SystemPrompt`，说明如何代表用户读/写日记。
- **Specialist**：通过 `AgentMeta`（`Name` + `IntendedUse`）向 Host 声明自己的能力，
  并实现 `Invokable` 或 `Streamable` 回调。注意每个专家可以只使用**局部能力的窄上下文**
  （如 `write_journal` 只负责追加写入），从而隔离复杂度。
- **切换回调**：`OnHandOff` 在每次交接时被调用，打印目标专家与参数，便于观测 / 调试。
- **图导出**：`hostMA.ExportGraph()` 可将整个多 Agent 图导出为 Mermaid 拓扑图（非关键路径）。

`answer_with_journal` 专家内部是一个并行图：

```mermaid
flowchart TD
    START --> JL[journal_loader<br/>加载当天日记]
    START --> QE[query_extractor<br/>抽取用户问题]
    JL --> TP[template<br/>聊天模板]
    QE --> TP
    TP --> MODEL[ChatModel]
    MODEL --> ENDX([END])
```

### 4.2 Plan-Execute-Reviser（计划-执行-修订）—— `multiagent/plan_execute`

用于规划一天的主题乐园游玩行程，采用"计划 -> 执行 -> 修正"循环，三个角色：

| 角色 | 职责 |
|------|------|
| **planner**（规划者） | 根据需求制定可执行的步骤列表 |
| **executor**（执行者） | 按计划逐步执行，通过工具查询乐园项目信息并生成行程 |
| **reviser**（修订者） | 检查执行者输出，满意则回复"最终答案"结束，否则打回 executor 重做 |

```mermaid
flowchart TD
    START --> PL[planner]
    PL --> P2L[planner_to_list]
    P2L --> EX[executor]
    EX --> EXB{有工具调用?}
    EXB -- 是 --> TL[tools]
    TL --> EX
    EXB -- 否 --> E2L[executor_to_list]
    E2L --> RE[reviser]
    RE --> REB{流式内容含<br/>"最终答案"?}
    REB -- 是 --> ENDX([END])
    REB -- 否 --> R2L[reviser_to_list]
    R2L --> EX
```

代码要点（`plan_execute/compose.go`）：

- **Messages 转换**：planner 用 DeepSeek 模型（不支持 ToolMessage），使用
  `convertMessagesForDeepSeek` 把工具调用/结果改写为文本；executor 用 Ark 模型，
  使用 `convertMessagesForArk` 保留原生 ToolMessage——**每个 Agent 可用不同模型**。
- **State**：`state{ messages []*schema.Message }` 记录全局上下文，`modelPreHandle`
  在每次模型调用前将历史累积进 state 并拼装 system prompt。
- **循环控制**：图中存在环（reviser -> executor），因此编译时使用
  `WithNodeTriggerMode(compose.AnyPredecessor)` + `WithMaxRunSteps(maxStep)` 防止死循环。
- **中间输出**：`intermediateOutputPrinter` 通过 callback 实时打印各 Agent 的推理、
  工具调用与结果（带颜色区分）。

### 两种模式的对比

| 维度 | Host-Specialists | Plan-Execute |
|------|------------------|--------------|
| 组织方式 | 一个 Host 路由到多个平级 Specialist | 计划的串行 / 反馈环 |
| 分工依据 | Host 模型根据 IntendedUse 决策 | planner 生成步骤清单 |
| 反馈机制 | HandOff 交接 + OnHandOff 回调 | Reviser 检查并打回 |
| 循环风险 | 低 | 高（需 MaxRunSteps 兜底） |
| 典型场景 | 多领域工具分工 | 多步骤、需校验输出的任务 |

---

## 5. Manus Agent 的实现

`manus/manus.go` 参考 [OpenManus](https://github.com/mannaandpoem/OpenManus) 实现一个
**OpenManus 风格的全能型 Agent**，可自主完成各类复杂任务（浏览器访问、代码执行、文件编辑等）。

```mermaid
flowchart TD
    START --> IC[InputConverter<br/>字符串 -> 消息列表]
    IC --> CM[ChatModel<br/>绑定工具]
    CM --> CMB{有工具调用?}
    CMB -- 是 --> TN[ToolsNode<br/>命令行 / 浏览器]
    TN --> CM
    CMB -- 否 --> HU[Human 节点<br/>可中断]
    HU --> HUB{用户最后一条<br/>是用户消息?}
    HUB -- 是 --> CM
    HUB -- 否 --> OC[OutputConverter<br/>消息 -> 字符串]
    OC --> ENDX([END])
```

核心特性：

- **图编排**：`InputConverter -> ChatModel -> 分支 -> ToolsNode / Human -> OutputConverter`。
- **工具能力**：
  - 浏览器操作：`browseruse.Tool` + DuckDuckGo 搜索（`duckduckgo.NewSearch`）；
  - 命令行：Docker 沙箱（`python:3.9-slim`，512MB / 单 CPU / 禁网 / 30s 超时）内的
    **Python 执行器** 与 **字符串替换编辑器**。
- **人机协同**：`Human` 节点通过 `Coninterrupt`（`WithInterruptBeforeNodes`）支持中断；
  主循环中询问用户是否继续 / 补充输入，通过 `CheckpointStore`（`inMemoryStore`）恢复执行。
- **State**：本地 `state{ History []*schema.Message; UserInput string }`，模型节点用
  state pre/post-handler 把消息追加进 History 并作为完整上下文喂给模型。
- **浏览器引导**：工具节点 post-handler 会根据上次是否是浏览器操作，向模型追加
  "下一步引导"（当前 URL、标签页、滚动、截图等）。
- **可观测性**：可选接入 Langfuse 与 CozeLoop 链路追踪，并内置终端日志回调。

主循环伪代码：

```text
for {
    result, err := agent.Invoke(...)          // 调用 Agent
    info, ok := compose.ExtractInterruptInfo(err)
    if ok {                                    // 在 Human 节点被中断
        询问用户是否继续 / 补充 userInput
        continue                               // 从 Checkpoint 恢复，携带新输入继续
    }
    打印最终结果; break
}
```

---

## 6. Deer-Go 研究团队协作

`deer-go/` 参考 [deer-flow](https://github.com/bytedance/deer-flow) 改写，是一个
**多 Agent 研究团队**系统，用于"提出研究任务 -> 制定计划 -> 分工调研/编程 -> 汇总结论报告"。

### 节点（Agent）列表（`biz/consts/consts.go`）

| Agent | 职责 |
|-------|------|
| `coordinator` | 协调器：理解用户需求，通过 `hand_to_planner` 工具把任务移交给规划器 |
| `planner` | 规划器：生成受 `json_schema` 约束的 Plan（步骤清单），支持迭代修正 |
| `reporter` | 报告器：汇总各步骤调研结果，生成最终结构化报告 |
| `researcher` | 研究员：基于 React 调用 MCP 工具进行调研 |
| `coder` | 程序员：基于 React 调用 python 系 MCP 工具进行代码类任务 |
| `research_team` | 研究团队：调度子图，把待执行步骤分发给 researcher / coder |
| `background_investigator` | 背景调查员：在规划前用 search 工具做深度调查 |
| `human_feedback` | 人机反馈节点：需要用户确认 / 修改计划时中断 |

### 总体流转

```mermaid
flowchart TD
    START --> CO[coordinator]
    CO -->|hand_to_planner| BG{开启背景调查?}
    BG -- 是 --> BI[background_investigator]
    BG -- 否 --> PL[planner]
    BI --> PL
    PL --> PLB{HasEnoughContext?}
    PLB -- 是 --> RP[reporter]
    PLB -- 否 --> HU[human_feedback<br/>确认/修改计划]
    HU -- 接受 --> RT[research_team]
    HU -- 修改 --> PL
    RT --> RB{存在未执行<br/>步骤?}
    RB -- Research --> RS[researcher]
    RB -- Processing --> CD[coder]
    RS --> RT
    CD --> RT
    RB -- 全部完成 & 达到MaxPlanIterations --> RP
    RP --> ENDX([END])
```

### 核心机制

**总图组装**（`biz/eino/builder.go`）：
- 用 `compose.NewGraph` 创建总图，注册全部子图节点；
- 每个子图出口都挂一个 `agentHandOff` 分支，读取 `state.Goto`（目标 Agent 名）决定下一步走向
  （即**手递手流转**，类似 State Machine）；
- 编译时启用 `WithNodeTriggerMode(AnyPredecessor)` + `WithCheckPointStore`，
  支持人机交互中断后的现场恢复。

**全局状态**（`biz/model/state.go`）：
- `State` 跨所有节点与迭代持久存在，字段包括 `Goto`（流转目标）、`CurrentPlan`、
  `PlanIterations`、`BackgroundInvestigationResults`、`Locale`、`InterruptFeedback`
  以及 `MaxPlanIterations` / `AutoAcceptedPlan` 等配置；
- `DeerCheckPoint` 实现 `compose.CheckPointStore`，用 map 按 checkPointID 保存序列化状态。

**协调器**（`coordinator.go`）：模型绑定 `hand_to_planner` 工具，router 解析工具调用，
记录 locale 并决定去 BackgroundInvestigator 或 Planner。

**规划器**（`planner.go`）：输出受 `json_schema` 约束的 `Plan`（含 Steps），router 决定
直接进入 reporter、转入 Human（人工确认）或递归重新规划。

**人机反馈**（`human_feedback.go`）：`routerHuman` 根据 `InterruptFeedback`
（`accepted` / `edit_plan`）决定是 `ResearchTeam` 还是回到 `Planner`；无反馈时返回
`compose.InterruptAndRerun` 中断图运行，配合 Checkpoint 在前端恢复后继续。

**研究团队**（`research_team.go`）：`routerResearchTeam` 从 `CurrentPlan` 中找第一个
`ExecutionRes == nil` 的步骤，按其 `StepType`（`Research` / `Processing`）派发给
Researcher 或 Coder；全部完成后若迭代数达到上限则进入 Reporter，否则回到 Planner 细化。

**研究员 / 程序员**：均基于 `react.NewAgent`（`MaxStep=40`），绑定 MCP 服务器工具，
并配置 `MessageModifier`（超长输入裁剪）与 `StreamToolCallChecker`（流式检测工具调用）。
Coder 只绑定名称以 `python` 开头的 MCP 工具。

---

## 7. 核心组件说明（State / Tools / Memory）

### State（状态）

Eino 图中状态分两类：

- **全局状态（Global State）**：`compose.WithGenLocalState` + `ProcessState` 读写，
  跨节点与迭代共享。如 Manus 的 `state`、Plan-Execute 的 `state.messages`、Deer-Go 的 `model.State`。
- **Checkpoint 持久化**：`compose.CheckPointStore`（`RegisterSerializableType` 注册类型 +
  `WithCheckPointStore` 注入），配合 `WithInterruptBeforeNodes` / `InterruptAndRerun`
  实现**人机交互中断与现场恢复**。Deer-Go 与 Manus 均演示了此机制。

典型用法（用 `compose.ProcessState` 读写）：

```go
compose.ProcessState[*model.State](ctx, func(_ context.Context, state *model.State) error {
    state.Goto = consts.Planner
    return nil
})
```

### Tools（工具）

工具实现 `tool.InvokableTool` 接口，两个方法：

```go
Info(ctx) (*schema.ToolInfo, error)         // 描述工具的名称、用途、参数（供模型理解）
InvokableRun(ctx, argumentsInJSON) (string, error)  // 实际执行，入参/出参均为 JSON 字符串
```

聚合工具的方式包括：

- `compose.ToolsNodeConfig`：把一批工具打包成一个工具节点（ReAct、Plan-Execute）；
- `model.WithTools(infos)`：为模型绑定工具描述；
- **MCP 服务器工具**：`mcp.GetTools(ctx, ...)` 动态拉取（Deer-Go 的 researcher / coder）；
- **服务端工具**：`agenticark` 的 `ServerTool`（如 `web_search`）；
- 工具中间件：`ToolCallMiddlewares`（如 `errorremover.Middleware()`）。

### Memory（记忆）

多轮持久化记忆的核心是把"历史消息"与"本轮新消息"序列化并存储：

- `memory.InMemoryStore`：进程内 map 实现（演示用）；
- `memory.RedisStore`：Redis 存储（生产可用）；
- 存储内容通过 **Gob 序列化**（`EncodeMessages` / `DecodeMessages`）；
- 支持按关键词 `Query` 检索历史；
- 每轮用 `react.WithMessageFuture()` 捕获本轮产生的完整消息，再 `store.Write(...)` 持久化；
  新轮次 `store.Read(...)` 恢复后再拼接用户输入。

**记忆在 Agent 内的另一种体现**：Manus / React 等 Agent 用 State 中的 `History` /
`Messages` 字段维护"本轮会话上下文"，配合 pre/post-handler 自动累积消息并喂给模型，
这是"工作记忆"，与跨会话的 `MemoryStore`（长期记忆）互补。

---

## 8. 流程图总览

### 8.1 ReAct 通用流程

```mermaid
flowchart TD
    START([输入]) --> SYSTEM[拼接 System/User 消息]
    SYSTEM --> MODEL[ChatModel]
    MODEL --> C{含工具调用?}
    C -- 是 --> TOOL[执行工具]
    TOOL --> MODEL
    C -- 否 --> DIR[继续推理]
    DIR --> FINAL([最终答案])
```

### 8.2 多 Agent 模式选型

```mermaid
flowchart LR
    subgraph Host[Host-Specialists]
        H[Host] --> S1[Specialist A]
        H --> S2[Specialist B]
    end
    subgraph PnE[Plan-Execute]
        P[Planner] --> E[Executor]
        E --> R[Reviser]
        R -->|不满意| E
        R -->|满意| DONE
    end
    subgraph Deer[Deer-Go 研究团队]
        C[Coordinator] --> PL[Planner]
        PL --> RT[Research Team]
        RT --> R1[Researcher]
        RT --> RD[Coder]
        RT --> RP[Reporter]
    end
```

### 8.3 各示例在仓库中的位置

| 能力 | 目录 |
|------|------|
| 标准 ReAct | `flow/agent/react/react.go` |
| Agentic ReAct | `flow/agent/react/agentic/` |
| ReAct + 记忆 | `flow/agent/react/memory_example/` |
| ReAct 动态参数 | `flow/agent/react/dynamic_option_example/` |
| ReAct 未知工具 | `flow/agent/react/unknown_tool_handler_example/` |
| Host-Specialists | `flow/agent/multiagent/host/journal/` |
| Plan-Execute | `flow/agent/multiagent/plan_execute/` |
| Manus | `flow/agent/manus/manus.go` |
| Deer-Go 团队 | `flow/agent/deer-go/` |
