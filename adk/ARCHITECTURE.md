# Eino ADK 架构与流程说明

> 本文档说明 `adk/` 目录下 Eino ADK（Agent Development Kit）示例的总体架构、核心概念、组件流程与各子目录用途。

## 1. ADK 是什么

**ADK (Agent Development Kit)** 是 CloudWeGo Eino 框架提供的 Agent 开发工具包（`github.com/cloudwego/eino/adk`，当前版本 v0.9.17）。它在 Eino 已有的 `compose`（图编排）、`components`（组件）基础之上，封装了构建、运行、组合 **Agent（智能代理）** 所需的通用能力，让开发者可以用少量代码快速搭建单智能体和多智能体应用。

### 核心概念

| 概念 | 说明 |
| --- | --- |
| **Agent（代理）** | 一个可被调用的执行单元，统一接口为 `Name()` / `Description()` / `Run()`，通过异步事件迭代器输出结果。 |
| **AgentInput / AgentEvent** | 代理的输入（消息 + 会话状态 + 工具选项）与输出事件（消息输出、动作、错误）。 |
| **Tool（工具）** | 代理可供模型调用的外部能力，用 `utils.InferTool` 基于函数签名自动生成参数 Schema。 |
| **Runner（运行器）** | 驱动 Agent 执行、管理事件流/检查点/流式输出的入口，支持 `Query` / `Run` / `Resume` / `ResumeWithParams`。 |
| **CheckPoint（检查点）** | 持久化代理执行状态，通过 `CheckPointStore` + `WithCheckPointID` 实现中断恢复、跨进程恢复。 |
| **Session / SessionValue（会话 / 会话值）** | 会话内共享数据：`AddSessionValue` / `GetSessionValue` 让不同工具之间传递状态，`ContextParams` 传递全局上下文参数。 |
| **Transfer（转移）** | 路由/主管代理将任务转发给子代理，通过 `adk.SetSubAgents` 注册子代理，事件中通过 `Action.TransferToAgent` 表示。 |
| **Interrupt（中断）** | 人机交互机制（审批、澄清、审查编辑等），通过 `tool.StatefulInterrupt` / `tool.CompositeInterrupt` 触发，配合 `ResumeWithParams` 恢复。 |
| **Middleware（中间件）** | 挂载在 ChatModelAgent 的 `Handlers` 上，在模型调用前后增强能力（文件系统、技能、动态工具、总结等）。 |
| **Action（动作）** | 代理执行中的关键行为事件：`TransferToAgent`（转移）、`Interrupted`（中断）、`Exit`（退出）。 |

### 项目模块关系

```
eino-examples (module: github.com/cloudwego/eino-examples)
│
├─ adk/            ← 本文档范围：ADK 示例（使用 github.com/cloudwego/eino/adk）
│   ├─ helloworld / agent / intro / agentic / cancel
│   ├─ human-in-the-loop / multiagent / middlewares
│   └─ common/（示例共享的模型、存储、打印、追踪、图工具封装）
│
├─ flow/           ← 更底层的"图/流程"示例（eino compose 直接编排）
└─ internal/logs    ← 共享日志工具
```

## 2. 目录结构说明

```
adk/
├── README.md                      # 示例总览
├── .example.env                   # 模型/追踪环境变量模板（MODEL_TYPE=ark|openai, COZELOOP_*）
├── ARCHITECTURE.md                # 本文档
│
├── helloworld/                    # 基础入门：一个最简 ChatModelAgent + Runner
├── agent/
│   └── ralph-loop/                # 自主迭代循环：每轮重新注入同一提示词，基于文件系统的外部状态 + 完成校验门
├── intro/                         # 官方文档摘录式入门示例（每个子目录是一个独立可运行 main）
│   ├── chatmodel/                 # ChatModelAgent 多轮对话 + 检查点恢复
│   │   └── subagents/             #   BookRecommendAgent（含澄清中断的子代理）
│   ├── custom/                    # 手动实现 Agent 接口（Name/Description/Run）的最小自定义代理
│   ├── workflow/                  # 工作流代理：组合子代理
│   │   ├── sequential/            #   SequentialAgent：流水线（规划→写作）
│   │   ├── parallel/              #   ParallelAgent：并行收集多种数据源
│   │   └── loop/                  #   LoopAgent：主代理↔批判代理的"思考-反思"循环
│   ├── session/                   # SessionValue：工具间共享会话数据
│   ├── transfer/                  # 路由代理按请求将任务转移给子代理
│   │   └── subagents/             #   WeatherAgent / ChatAgent / RouterAgent
│   ├── agent_with_summarization/  # 对话总结中间件：长对话上下文压缩
│   └── http-sse-service/          # 用 Hertz 把 Runner 暴露为 HTTP SSE 服务
│
├── agentic/                       # AgenticModel（服务端工具 + 思考能力）示例
│   ├── research_assistant/        # 类型化代理：服务端搜索 + 本地工具 + 文件系统中间件 + AgenticMessage
│   └── retry_max_output_tokens/   # max_output_tokens 截断时的重试
│
├── cancel/
│   └── graceful-exit/             # 取消机制（WithCancel/WithRecursive）与从检查点恢复
│
├── middlewares/                   # ChatModelAgent 中间件示例
│   ├── skill/                     # 技能中间件：从文件系统加载并动态装载技能（含 workdir/skills）
│   └── dynamictool/toolsearch/    # 动态工具搜索：从大工具库按意图动态注入相关工具
│
├── human-in-the-loop/            # 人机交互（中断/恢复）模式，从简到繁编号
│   ├── 1_approval/                #   敏感操作审批（Y/N）
│   ├── 2_review-and-edit/         #   审查并编辑工具参数
│   ├── 3_feedback-loop/           #   写手/审查者迭代反馈循环
│   ├── 4_follow-up/               #   信息不足时追问澄清
│   ├── 5_supervisor/              #   Supervisor + 审批
│   ├── 6_plan-execute-replan/     #   规划-执行-重规划 + 审查编辑
│   ├── 7_deep-agents/             #   Deep Agent + 追问
│   └── 8_supervisor-plan-execute/ #   嵌套 Supervisor 与 plan-execute + 中断
│
├── multiagent/                    # 多 Agent 协作
│   ├── supervisor/                #   基础 Supervisor（主管 + 研究 + 数学）
│   ├── plan-execute-replan/       #   规划-执行-重规划（旅行助手）
│   ├── layered-supervisor/        #   嵌套 Supervisor（一个 supervisor 作为另一个的子代理）
│   ├── integration-project-manager/#  项目管理者：Supervisor 集成（研究/编码/审查 + 多次中断恢复）
│   ├── deep/                      #   Deep Agent（代码代理 + 搜索代理，文件任务）
│   └── integration-excel-agent/   #   Excel Agent：ADK 完整集成案例
│
└── common/                        # 示例共享的公共工具
    ├── model/chat_model.go        #   统一创建 Ark/OpenAI 模型 + 模型输入日志回调
    ├── prints/util.go             #   Event()：人类可读的代理事件打印
    ├── store/store.go             #   基于内存的 CheckPointStore 实现
    ├── trace/coze_loop.go         #   CozeLoop 链路追踪集成（可选）
    └── tool/                      #   人机交互通用工具
        ├── approval_wrapper.go    #   审批包装器（InvokableApprovableTool）
        ├── review_edit_wrapper.go #   审查-编辑包装器
        ├── follow_up_tool.go      #   追问澄清工具
        └── graphtool/             #   将 compose Graph/Chain/Workflow 封装为 Agent 工具（含 4 个示例）
```

## 3. 核心组件介绍

### 3.1 Agent（代理）

所有代理实现统一的 `Agent` 接口。最小实现见 `intro/custom/myagent.go`：

```go
type Agent interface {
    Name(ctx context.Context) string
    Description(ctx context.Context) string
    Run(ctx context.Context, input *AgentInput, options ...AgentRunOption) *AsyncIterator[*AgentEvent]
}
```

**AgentEvent** 包含三类核心内容：

- `Output.MessageOutput`：完整消息或流式消息（`Message` / `MessageStream`）；
- `Action`：`TransferToAgent`（转移）/ `Interrupted`（中断）/ `Exit`（退出）；
- `Err`：执行错误。

ADK 提供了多种内置 Agent 工厂：

| 工厂 | 用途 |
| --- | --- |
| `adk.NewChatModelAgent` | 最常用：ChatModel + Tools 的 ReAct 代理，支持 `Handlers` 中间件、`MaxIterations`、`Exit` 工具。 |
| `adk.NewSequentialAgent` | 顺序工作流，前一个子代理输出作为下一个输入。 |
| `adk.NewParallelAgent` | 并行工作流，同时把查询分发给全部子代理。 |
| `adk.NewLoopAgent` | 循环工作流，主/批判子代理之间迭代，`MaxIterations` 限次数。 |
| `adk.NewTypedChatModelAgent[T]` | 类型化代理，消息类型可自定义（如 `schema.AgenticMessage`）。 |
| `adk.NewAgentTool` | 把子代理包装成工具，供外层代理调用，形成嵌套代理拓扑。 |

### 3.2 Runner（运行器）

`adk.NewRunner(ctx, RunnerConfig{Agent, EnableStreaming, CheckPointStore})` 是唯一执行入口：

| 方法 | 用途 |
| --- | --- |
| `Query(ctx, prompt, opts...)` | 以字符串提示词发起一轮执行。 |
| `Run(ctx, messages, opts...)` | 以消息数组发起一轮执行。 |
| `Resume(ctx, checkpointID, opts...)` | 从检查点恢复（无用户补充数据）。 |
| `ResumeWithParams(ctx, checkpointID, *ResumeParams)` | 从检查点恢复并注入中断目标的参数（审批结果、澄清输入等）。 |

常用 `RunOption`：
- `adk.WithCheckPointID(id)`：绑定检查点 ID；
- `adk.WithToolOptions(opts)`：向工具节点传递运行选项（如用户澄清输入）；
- `adk.WithChatModelOptions(opts)`：传递模型级参数（AgenticModel 的服务端工具、思考开关）；
- `adk.WithCancel()` / `WithAgentCancelMode` / `WithRecursive` / `WithAgentCancelTimeout`：取消机制（见 `cancel/graceful-exit`）。

### 3.3 Session 与 SessionValue

`intro/session/session_values.go` 演示在**同一会话的多个工具之间**共享数据：

```go
adk.AddSessionValue(ctx, "user-name", in.Name) // 写入
adk.GetSessionValue(ctx, "user-name")          // 读取
```

更广泛的上下文参数通过 `adk.ContextParams` 体系传递（见 `multiagent/deep/params`），例如工作目录、任务 ID、文件预览等，供代理和工具跨环节读取。

### 3.4 Transfer（转移）

`intro/transfer` 演示路由代理（RouterAgent）把任务转移给最合适的子代理：

1. 通过 `adk.SetSubAgents(ctx, router, []Agent{chat, weather})` 注册子代理；
2. 模型指令描述各子代理的职责；
3. 事件流中通过 `Action.TransferToAgent.DestAgentName` 体现转移过程；
4. 没有任何子代理能处理时，路由代理向用户说明无法处理。

### 3.5 CheckPoint（检查点）与人机交互

`human-in-the-loop/*` 是检查点 + 中断机制的集中演示，通用流程：

1. Runner 配置 `CheckPointStore`（示例使用内存版 `store.NewInMemoryStore`，生产可换 Redis/DB）；
2. 以固定 `CheckPointID` 运行，代理在调用敏感工具前通过 `tool.StatefulInterrupt` 抛出中断；
3. 消费事件，从 `Action.Interrupted.InterruptContexts[0].ID` 取 `interruptID`，从 `Info` 取展示信息（如 `ApprovalInfo`、`ReviewEditInfo`）；
4. 在终端读取用户决定，构造结果（`ApprovalResult` / `ReviewEditResult` / 澄清文本）；
5. 用 `Runner.ResumeWithParams(..., Targets: {interruptID: result})` 恢复，代理继续执行。

### 3.6 Middleware（中间件）

ChatModelAgent 的 `Handlers []ChatModelAgentMiddleware` 提供了代理级拦截与增强：

| 中间件 | 来源包 | 能力 |
| --- | --- | --- |
| 对话总结 | `adk/middlewares/summarization` | 上下文 token 超阈值时自动压缩历史（`agent_with_summarization`）。 |
| 文件系统 | `adk/middlewares/filesystem` | 注入读写/编辑文件工具，`StreamingShell` 支持流式命令（`middlewares/skill`、`agentic/research_assistant`）。 |
| 技能 | `adk/middlewares/skill` | 从 `skills` 目录把提示词模板映射为技能，模型按名加载执行。 |
| 动态工具搜索 | `adk/middlewares/dynamictool/toolsearch` | 工具库很大时按意图动态筛选相关工具注入（`middlewares/dynamictool/toolsearch`）。 |

### 3.7 AgenticModel（智能体模型）

`agentic/` 演示新一代 `AgenticModel`，它把搜索等能力作为**服务端工具**内置于模型，并原生支持思考/推理，配套消息类型为 `schema.AgenticMessage`：

- `research_assistant`：类型化代理（`NewTypedChatModelAgent[*schema.AgenticMessage]`）组合 AgenticModel + 本地工具 + 文件系统中间件，用 `NewTypedRunner[*schema.AgenticMessage]` 运行；
- `retry_max_output_tokens`：模型输出被 `max_output_tokens` 截断时自动重试。

### 3.8 高级模式（multiagent）

| 模式 | 实现 | 说明 |
| --- | --- | --- |
| **Supervisor** | `adk/prebuilt/supervisor` | 主管代理一次一个地分派任务给子代理，配 `ExitTool` 结束。子代理被注入转移工具，可将结果回传/继续转派。 |
| **Plan-Execute-Replan** | `adk/prebuilt/planexecute` | `NewPlanner`（拆解计划）+ `NewExecutor`（GenInputFn 注入目标/计划/已完成步骤/当前步骤，单步执行）+ `NewReplanner`（根据结果重规划或收尾）。 |
| **Deep Agent** | `adk/prebuilt/deep` | 规划-执行-重规划 + 代码能力，`operator`（本地文件/命令行）提供沙箱级操作，适合文件/数据任务；`playground/` 存放输入与工作目录。 |

## 4. 主要流程图

### 4.1 单个 ChatModelAgent 的 ReAct 执行流程（helloworld 起步）

```mermaid
flowchart LR
    U[用户输入] --> R[Runner.Run/Query]
    R --> A[ChatModelAgent]
    A --> M[ChatModel]
    M -->|工具调用| TN[ToolsNode]
    TN -->|工具结果| M
    M -->|最终回复| A
    A -->|AgentEvent 流| S[消费事件并输出]
    S -->|Action.Exit 或流结束| E[完成]
```

### 4.2 中断 → 检查点 → 恢复（human-in-the-loop）

```mermaid
sequenceDiagram
    participant U as 用户
    participant R as Runner
    participant A as ChatModelAgent
    participant T as 工具(带审批包装器)
    participant S as CheckPointStore

    U->>R: Query("订票...", WithCheckPointID("1"))
    R->>A: 执行 ReAct
    A->>T: 调用 BookTicket
    T->>A: StatefulInterrupt(审批信息)
    A->>R: AgentEvent{Action.Interrupted, interruptID}
    R->>S: 保存检查点
    S-->>R: ok
    R-->>U: 展示"是否批准？"
    U->>R: 输入 Y
    R->>R: ResumeWithParams(checkpointID, {interruptID: ApprovalResult})
    R->>S: 读取检查点
    S-->>R: 状态
    R->>A: 从中断处继续
    A->>T: InvokableRun(参数)
    T-->>A: 执行结果
    A-->>R: 最终回复 / Action.Exit
    R-->>U: 输出
```

### 4.3 Transfer 路由分发（intro/transfer）

```mermaid
flowchart TD
    Q[用户请求] --> Router[RouterAgent]
    Router -->|SetSubAgents 注册| Sub{任务匹配}
    Sub -->|天气问题| W[WeatherAgent → get_weather]
    Sub -->|闲聊/通用| C[ChatAgent]
    Sub -->|无代理可处理| X[提示用户无法处理]
    W --> Out
    C --> Out[事件流含 transfer 动作 + 结果]
```

### 4.4 Supervisor 多代理协作（multiagent/supervisor）

```mermaid
flowchart TD
    Q[用户查询 GDP 问题] --> S[supervisor 主管 ChatModelAgent]
    S -->|transfer| R[research_agent<br/>search 检索数据]
    R -->|结果回传| S
    S -->|transfer| M[math_agent<br/>add / multiply / divide]
    M -->|计算结果回传| S
    R -.->|未知工具处理| S
    S -->|ExitTool| E[结束]
```

### 4.5 Loop 反思迭代（intro/workflow/loop）

```mermaid
flowchart TD
    Q[查询] --> Main[main_agent 生成答案]
    Main --> Crit[critique_agent 评审与建议]
    Crit -->|继续改进| Main
    Crit -->|达到 MaxIterations=5| Done[输出最终答案]
```

### 4.6 自主迭代循环 Ralph Loop（agent/ralph-loop）

```mermaid
flowchart TD
    T1[Turn 1: 重新注入同一提示词<br/>全新上下文窗口] --> T2{输出含完成承诺?}
    T2 -->|否| Tprev[通过持久化工具发现上一轮成果]
    Tprev --> T2n[Turn n+1]
    T2n --> T2
    T2 -->|是| V{VerifyCompletion 校验}
    V -->|通过| Done[完成]
    V -->|拒绝| Tprev
    T2 -.->|超 MaxTurns| Force[强制终止]
```

## 5. 各子目录示例的用途与关系

### 学习路径（推荐顺序）

```
helloworld                    ← 第一步：极简 ChatModelAgent + Runner
intro/custom                  ← 理解 Agent 接口本质
intro/chatmodel               ← 多轮对话 + 检查点
intro/transfer                ← 子代理路由转移
intro/workflow/*              ← 顺序 / 并行 / 循环组合
intro/session                 ← 会话数据共享
intro/agent_with_summarization← 长对话中间件
agent/ralph-loop              ← 自主迭代（短上下文 + 外部状态）
multiagent/*                  ← 多智能体协作模式
human-in-the-loop/*           ← 加入人机交互（审批/澄清/审查）
agentic/*                     ← AgenticModel（服务端工具/思考）
middlewares/*                 ← 文件系统 / 技能 / 动态工具
cancel/graceful-exit          ← 取消与恢复
intro/http-sse-service        ← 把 Runner 暴露为 HTTP SSE 服务
```

### 层次关系

- **基础能力层**：`helloworld`、`intro/*`、`common/*` 覆盖 Agent / Runner / Session / Transfer / Workflow / CheckPoint 全部基础概念。
- **增强能力层**：`middlewares/*`（文件系统、技能、动态工具）、`agentic/*`（AgenticModel）、`cancel/*`（取消恢复）为 Agent 增加中间件与运行控制能力。
- **编排模式层**：`multiagent/*` 演示 Supervisor、Plan-Execute-Replan、Deep、嵌套 Supervisor 等组合模式。
- **人机协作层**：`human-in-the-loop/*` 在编排模式之上叠加中断/恢复，实现审批、澄清、审查、反馈等闭环。
- **公共支撑**：`common/*` 被上述示例共享（模型创建、事件打印、检查点存储、链路追踪、图工具、审批/审查/澄清包装器）。

### 相互复用关系

```
multiagent/integration-excel-agent  ──复用──► common/model、common/prints、common/trace
multiagent/deep                      ──复用──► common/model、common/prints、common/trace
multiagent/supervisor                ──复用──► common/model、common/prints、common/trace、flow/agent/.../tools
human-in-the-loop/1~8                ──复用──► common/{store,tool,prints}
intro/transfer                       ──复用──► common/model、common/prints
agentic/research_assistant           ──复用──► common/model、common/prints
common/tool/graphtool                ──被 common/tool 包装器与独立示例使用，可作 Agent 工具注入任意代理
```

## 6. 如何使用 ADK 构建 Agent

### 6.1 最小可运行骨架

```go
ctx := context.Background()

// 1. 创建模型（示例统一入口：common/model.NewChatModel()，支持 Ark/OpenAI）
cm := model.NewChatModel()

// 2. 创建工具（基于函数签名自动推断参数 Schema）
searchTool, _ := utils.InferTool("search", "search the web", func(ctx context.Context, q *SearchReq) (string, error) { ... })

// 3. 创建代理
agent, _ := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
    Name:        "MyAgent",
    Description: "what it does",
    Instruction: "system prompt / 行为指令",
    Model:       cm,
    ToolsConfig: adk.ToolsConfig{
        ToolsNodeConfig: compose.ToolsNodeConfig{
            Tools: []tool.BaseTool{searchTool},
        },
    },
    Handlers: []adk.ChatModelAgentMiddleware{ /* 可选中间件 */ },
    MaxIterations: 10,
})

// 4. 创建 Runner 并运行
runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
iter := runner.Query(ctx, "your question")

// 5. 消费事件
for {
    event, ok := iter.Next()
    if !ok { break }
    if event.Err != nil { log.Fatal(event.Err) }
    prints.Event(event) // or 手动处理 event.Output / event.Action
}
```

### 6.2 常用环境变量（见 `adk/.example.env`）

| 变量 | 说明 |
| --- | --- |
| `MODEL_TYPE` | `ark` 或 `openai`（默认），由 `common/model.NewChatModel()` 读取。 |
| `ARK_API_KEY` / `ARK_MODEL` / `ARK_BASE_URL` | 火山方舟模型配置。 |
| `OPENAI_API_KEY` / `OPENAI_MODEL` / `OPENAI_BASE_URL` / `OPENAI_BY_AZURE` | OpenAI / Azure OpenAI 配置。 |
| `COZELOOP_API_TOKEN` / `COZELOOP_WORKSPACE_ID` | 可选：启用 CozeLoop 链路追踪。 |

### 6.3 快速建议

- **构建单体 Agent**：`NewChatModelAgent` + Tools + Instruction，先跑通再迭代。
- **需要多轮/恢复**：Runner 配 `CheckPointStore`，用 `WithCheckPointID` + `Resume`。
- **需要人工介入**：用 `human-in-the-loop/common/tool` 的审批/审查/澄清包装器包装敏感工具。
- **需要多智能体**：按需求选 Supervisor、Plan-Execute-Replan、Parallel/Sequential/Loop 或 Deep Agent。
- **需要长上下文**：挂 `summarization` 中间件。
- **对外提供能力**：参考 `intro/http-sse-service` 用 Hertz + SSE 暴露 Runner。

## 7. 总结

Eino ADK 以 **Agent / Runner / Event 事件流** 为核心，向上提供内置 Agent 工厂、子代理组合能力（Transfer、Supervisor、Workflow、Deep），向下通过 **CheckPoint / Interrupt** 支持状态持久化与人机协作，通过 **Middleware** 与 **AgenticModel** 扩展模型与工具能力。`adk/` 示例目录按照「基础 → 增强 → 编排 → 人机协作」层层递进，配合 `common/` 公共支撑，可作为开发各类 Agent 应用的功能索引与骨架参考。