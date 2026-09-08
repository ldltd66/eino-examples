# Compose 编排模式架构说明

本文档介绍 eino 框架中 `compose` 包的编排模式架构，涵盖 Chain、Graph、Workflow 三种编排模式以及 Batch 批处理模式。所有示例代码位于 `compose/` 目录下。

---

## 1. Compose 是什么

`compose`（`github.com/cloudwego/eino/compose`）是 eino 的核心编排包。它提供了一套"构建器"（Builder）风格的 API，将一个个独立的组件（Lambda、ChatModel、ChatTemplate、ToolNode 等）组合成复杂的执行编排（Graph、Chain、Workflow），最终统一编译为可执行的 `Runnable`。

### 核心概念

| 概念 | 说明 |
| --- | --- |
| **节点（Node）** | 编排中的最小执行单元，如 `Lambda`、`ChatModel`、`ToolNode`、子编排等 |
| **边（Edge）/ 依赖（Dependency）** | 节点之间的连接关系，决定数据流向和执行顺序 |
| **START / END** | 特殊的内置节点，分别标记编排的入口与出口（`compose.START` / `compose.END`） |
| **Branch** | 条件分支节点，根据运行时结果返回目标节点名，实现分支/循环 |
| **State（局部状态）** | 跨节点共享的局部状态，可被分支条件读取，支持有状态决策 |
| **Runnable** | 编译后的可执行对象，支持 `Invoke`（一次性执行）、`Stream`（流式）等调用 |
| **Compile（编译）** | 将编排定义编译为 Runnable 的过程，可附带各种编译选项 |

### Node（节点）类型

| 节点类型 | 说明 |
| --- | --- |
| `InvokableLambda` | 普通的函数节点，输入/输出均为具体值 |
| `StreamableLambda` | 支持流式输入/输出的函数节点 |
| `TransformableLambda` | 接收 `StreamReader` 并返回 `StreamReader` 的转换节点 |
| `ChatTemplate` / `ChatModel` | 提示词模板节点 / 聊天模型节点 |
| `ToolNode` | 工具调用节点，可执行一个或多个工具 |
| `Parallel` | 并行节点，多个子任务同时执行并合并结果 |
| `Passthrough` | 透传节点，原样传递数据 |
| `Graph / Chain / Workflow` | 作为子编排嵌套使用 |

---

## 2. 三种编排模式对比

### 2.1 对比总览

| 维度 | **Chain（链）** | **Graph（图）** | **Workflow（工作流）** |
| --- | --- | --- | --- |
| **结构** | 线性"流水线"，节点顺序执行 | 有向图，可任意分支/循环/合并 | 有向图 + 显式的数据/控制依赖 |
| **语法** | 链式 API（`AppendXxx`），最简洁 | 节点 + 边 API（`AddXxxNode` + `AddEdge`） | 节点 + 依赖 API（`AddXxxNode` + `AddInput`） |
| **数据流转** | 上一个节点输出 = 下一个节点输入（ALL-to-ALL） | 边传递：上游完整输出作为下游输入 | 字段映射（Field Mapping）精细控制 |
| **分支** | `AppendBranch`（内置支持） | `AddBranch` 条件分支 | `AddBranch` + `AddDependency` |
| **循环** | 不支持 | 支持（Branch 回到前驱节点，需 `WithMaxRunSteps` 防死循环） | 支持 |
| **并行** | `AppendParallel`（内置的并行节点） | 通过多子节点入边自然并行 | 通过仅数据/仅控制依赖实现并行 |
| **本质** | Graph 的语法糖，编译后即 Graph | 最基础的编排原语 | 依赖图（DAG）语义，数据映射最精细 |

> **核心区别一句话：** Chain 是"线性流水线"（简单但不能分叉），Graph 是"自由图"（灵活但数据整包传递），Workflow 是"数据感知的依赖图"（能精确控制每个字段流向哪个节点）。

### 2.2 三种模式的 Mermaid 图

```mermaid
graph LR
    subgraph Chain["Chain（线性流水线）"]
        cA[输入] --> cB[Lambda 预处理]
        cB --> cC[Branch 分支]
        cC --> cD[Parallel 并行]
        cD --> cE[输出]
    end

    subgraph Graph["Graph（自由图）"]
        gA[START] --> gB[prompt 模板]
        gB --> gC[ChatModel]
        gC --> gD{Branch 是否调用工具?}
        gD -- 是 --> gE[ToolNode]
        gD -- 否 --> gZ[END]
        gE --> gC
    end

    subgraph Workflow["Workflow（依赖图 + 字段映射）"]
        wA[START] -->|MapFields SubStr→SubStr| wB[c1 统计]
        wA -->|MapFieldPaths Content→FullStr| wB
        wA -->|MapFieldPaths ReasoningContent→FullStr| wC[c2 统计]
        wB -->|ToField content_count| wD[END]
        wC -->|ToField reasoning_content_count| wD
    end
```

---

## 3. 目录结构说明

```
compose/
├── ARCHITECTURE.md             # 本文档
├── chain/                      # Chain 链式编排
│   └── main.go                 # 角色扮演链示例（Lambda/Branch/Parallel/子链）
├── graph/                      # Graph 图编排
│   ├── simple/                 # 基础图：模板 → 模型（Invoke + Stream）
│   ├── state/                  # 局部状态图：多轮翻译（翻译→审校→分支循环）
│   ├── tool_call_once/         # 工具调用图：ReAct 单次工具调用
│   ├── async_node/             # 异步节点：后台报表生成 + 实时流式转写
│   └── react_with_interrupt/   # 中断恢复：Human-in-the-loop 机票预订
├── workflow/                   # Workflow 工作流编排
│   ├── 1_simple/               # 最简 Workflow：START → Lambda → END
│   ├── 2_field_mapping/        # 字段映射：MapFields / MapFieldPaths / ToField
│   ├── 3_data_only/            # 仅数据依赖：WithNoDirectDependency
│   ├── 4_control_only_branch/  # 仅控制依赖 + 条件分支：AddDependency
│   ├── 5_static_values/        # 静态值注入：SetStaticValue
│   └── 6_stream_field_map/     # 流式字段映射：TransformableLambda + 静态值
└── batch/                      # Batch 批处理编排
    ├── batch/                  # BatchNode 组件库（types/options/store/node）
    ├── main.go                 # 7 个场景演示（并发、中断/恢复、Reduce 等）
    └── README.md               # BatchNode 使用文档
```

---

## 4. 各模式使用场景与示例

### 4.1 Chain 链式编排

**适用场景：** 处理流程固定、线性的场景，如"输入 → 预处理 → 条件分支 → 并行处理 → 模型回答 → 后处理"。适合快速构建，语法最简洁。

**示例：** `compose/chain/main.go` 角色扮演链

```mermaid
flowchart LR
    A[输入 map] --> B[Lambda 预处理]
    B --> C{Branch 随机分支}
    C -->|"b1"| D1[Lambda role=cat]
    C -->|"b2"| D2[Lambda role=dog]
    D1 --> E[Passthrough]
    D2 --> E
    E --> F[Parallel: role + input]
    F --> G[子链: ChatTemplate → ChatModel]
    G --> H[Lambda 提取文本]
    H --> I[输出 string]
```

**链式 API 一览：**

| 方法 | 作用 |
| --- | --- |
| `AppendLambda` | 追加函数节点 |
| `AppendBranch` | 追加条件分支（`NewChainBranch(cond).AddLambda("b1", ...)`） |
| `AppendPassthrough` | 追加透传节点 |
| `AppendParallel` | 追加并行节点（`NewParallel().AddLambda(name, fn)`） |
| `AppendGraph` / `AppendChatTemplate` / `AppendChatModel` | 追加子图 / 提示词模板 / 模型节点 |

### 4.2 Graph 图编排

**适用场景：** 需要分支、循环、并行、状态共享的复杂流程，如 ReAct 智能体、多轮翻译、工具调用。是最灵活、最底层的编排原语。

**子目录示例：**

| 示例 | 场景 | 关键特性 |
| --- | --- | --- |
| `simple` | 天气问答聊天机器人 | 最基本的 `AddChatTemplateNode` / `AddChatModelNode` / `AddEdge`，支持 Invoke 与 Stream |
| `state` | 多轮翻译助手 | `WithGenLocalState` 局部状态、`WithStatePreHandler`/`WithStatePostHandler`、`ProcessState` 读取、Branch 中基于 State 决策形成循环 |
| `tool_call_once` | 房产经纪人（ReAct） | `NewToolNode`、`StreamGraphBranch`（流式分支）、模型工具调用后走工具节点 |
| `async_node` | 后台报表 + 实时转写 | `InvokableLambda` 中异步等待 channel、`StreamableLambda` + `StreamReaderWithConvert` |
| `react_with_interrupt` | 机票预订（Human-in-the-loop） | `WithInterruptBeforeNodes`、`WithCheckPointStore`、`ExtractInterruptInfo`、`WithStateModifier` 恢复 |

**simple 示例流程：**

```mermaid
flowchart LR
    A[START] --> B[prompt 模板]
    B --> C[ChatModel]
    C --> D[END]
```

**state 示例流程（含循环）：**

```mermaid
flowchart TD
    A[START] --> B[translate]
    B --> C[review]
    C --> D{Branch 质量达标?}
    D -->|"否"| B
    D -->|"是"| E[END]
```

**react_with_interrupt 示例流程（Human-in-the-loop）：**

```mermaid
flowchart LR
    A[START] --> B[ChatTemplate]
    B --> C[ChatModel]
    C --> D{Branch 是否调用工具?}
    D -->|"是"| E[ToolsNode]
    E -->|"执行前中断, 人工确认/修改参数后恢复"| C
    D -->|"否"| F[END]
```

### 4.3 Workflow 工作流编排

**适用场景：** 需要精确控制数据在节点间流转、需要并行执行且依赖清晰、输入输出结构固定的场景。字段映射能力是 Workflow 的最大价值。

**子目录示例：**

| 示例 | 场景 | 关键特性 |
| --- | --- | --- |
| `1_simple` | 整数转字符串 | 最简 Workflow：`AddInput(compose.START)` 同时建立控制依赖 + 数据依赖 |
| `2_field_mapping` | 子串计数统计 | `MapFields`（字段映射）、`MapFieldPaths`（嵌套路径映射）、`ToField`（输出映射到字段） |
| `3_data_only` | 计算器（先加后乘） | `WithNoDirectDependency()` 创建"仅数据依赖"，节点可并行 |
| `4_control_only_branch` | 竞价场景 | `AddDependency` 创建"仅控制依赖"，`AddBranch` 条件分支 |
| `5_static_values` | 竞价 + 预算 | `SetStaticValue` 注入固定预算值 |
| `6_stream_field_map` | 流式子串计数 | `TransformableLambda` + `SetStaticValue` + `schema.ErrNoValue` 跳过无效 chunk |

**field_mapping 示例流程：**

```mermaid
flowchart LR
    A[START] -->|"MapFieldPaths Message.Content→FullStr<br/>MapFields SubStr→SubStr"| B[c1 内容计数]
    A -->|"MapFieldPaths Message.ReasoningContent→FullStr<br/>MapFields SubStr→SubStr"| C[c2 推理计数]
    B -->|"ToField content_count"| D[END]
    C -->|"ToField reasoning_content_count"| D
```

**control_only_branch 示例流程：**

```mermaid
flowchart LR
    A[START] --> B[b1 出价+1]
    B --> C{Branch b1>5.0?}
    C -->|"是"| E[END]
    C -->|"否"| D[b2 出价+2]
    D --> E
    B -.->|"仅控制依赖 AddDependency"| F[announcer 播报]
```

> **依赖类型小结（Workflow 的精髓）：**
> - `AddInput(src)`：**控制依赖 + 数据依赖**（上游完成后下游执行，并传递数据）
> - `AddInputWithOptions(src, mapping, WithNoDirectDependency())`：**仅数据依赖**（传递数据但不影响执行时机，可并行）
> - `AddDependency(src)`：**仅控制依赖**（上游完成后下游执行，但不传数据）

---

## 5. 核心 API 说明

### 5.1 节点添加 API

| API | 模式 | 说明 |
| --- | --- | --- |
| `graph.AddLambdaNode(name, lambda, opts...)` | Graph / Workflow | 添加函数节点，`opts` 可带 `WithStatePreHandler` / `WithStatePostHandler` / `WithNodeName` 等 |
| `graph.AddChatTemplateNode(name, tpl)` | Graph / Workflow | 添加提示词模板节点 |
| `graph.AddChatModelNode(name, model, opts...)` | Graph / Workflow | 添加聊天模型节点 |
| `graph.AddToolsNode(name, toolsNode, opts...)` | Graph / Workflow | 添加工具节点 |
| `chain.AppendLambda(lambda)` | Chain | 追加函数节点 |
| `compose.InvokableLambda(fn)` | 通用 | 构造可调用函数节点 |
| `compose.StreamableLambda(fn)` | 通用 | 构造流式函数节点 |
| `compose.TransformableLambda(fn)` | 通用 | 构造流式转换节点 |
| `compose.NewParallel()` | Chain | 构造并行节点容器 |
| `compose.NewGraphBranch(fn, targets)` / `compose.NewChainBranch(fn)` | 通用 | 构造条件分支 |

**示例：AddLambdaNode + State 处理器**

```go
g := compose.NewGraph[string, string](compose.WithGenLocalState(func(ctx context.Context) *translateState {
    return &translateState{}
}))

g.AddLambdaNode("translate", newTranslateNode(),
    compose.WithStatePreHandler(roundIncrement), // 节点执行前修改 State
)
```

### 5.2 连线 API

| API | 模式 | 说明 |
| --- | --- | --- |
| `graph.AddEdge(from, to)` | Graph | 添加一条有向边，上游完整输出作为下游输入 |
| `graph.AddBranch(from, branch)` | Graph / Workflow | 从节点分叉，按返回的目标名路由 |
| `workflow.AddInput(src, mappings...)` | Workflow | 建立控制依赖 + 数据依赖，可带字段映射 |
| `workflow.AddInputWithOptions(src, mappings, opts...)` | Workflow | 带选项的输入连接（如 `WithNoDirectDependency`） |
| `workflow.AddDependency(src)` | Workflow | 仅控制依赖，不传数据 |
| `workflow.SetStaticValue(fieldPath, value)` | Workflow | 为节点输入字段注入静态值 |

### 5.3 字段映射 API（Workflow）

| API | 说明 |
| --- | --- |
| `compose.MapFields(srcField, dstField)` | 单字段映射：源字段 → 目标字段 |
| `compose.MapFieldPaths(srcPath, dstPath)` | 路径映射：支持嵌套字段（如 `Message.Content`） |
| `compose.ToField(fieldName)` | 将上游**完整输出**映射为下游输入/输出的某个字段 |
| `compose.FromField(fieldName)` | 从输入中提取某个字段作为节点输入 |

### 5.4 编译与执行 API

| API | 说明 |
| --- | --- |
| `NewChain[I, O]()` / `NewGraph[I, O]()` / `NewWorkflow[I, O]()` | 创建编排（I 输入类型，O 输出类型） |
| `chain.Compile(ctx, opts...)` / `graph.Compile(...)` / `workflow.Compile(...)` | 编译为 `Runnable[I, O]` |
| `runnable.Invoke(ctx, input)` | 一次性执行，返回完整结果 |
| `runnable.Stream(ctx, input)` | 流式执行，返回 `*schema.StreamReader[O]` |
| `runnable.Transform(ctx, streamIn)` | 流式转换执行（Workflow） |

**常用编译选项（`GraphCompileOption`）：**

| 选项 | 说明 |
| --- | --- |
| `WithMaxRunSteps(n)` | 限制最大执行步骤，防止死循环 |
| `WithGraphName(name)` | 设置图名称，用于调试与追踪 |
| `WithGraphCompileCallbacks(handler)` | 编译期回调，如 Mermaid 图生成（`visualize.NewMermaidGenerator`） |
| `WithCheckPointStore(store)` | 设置 checkpoint 存储，支持中断恢复 |
| `WithInterruptBeforeNodes(nodes)` | 在指定节点执行前触发中断 |
| `WithGenLocalState(gen)` | 指定局部 State 的生成函数 |
| `WithCallbacks(handler)` | 设置回调处理器 |

---

## 6. Batch 批处理模式

### 6.1 是什么

`compose/batch` 提供一个可复用的 **BatchNode** 组件：接受 `[]I`（输入切片），对每个元素运行一个内部的 Graph/Workflow，返回 `[]O`（输出切片）。支持配置并发度、错误处理与中断/恢复（Human-in-the-loop）。

**示例业务场景：** 文档审核流水线——合规团队批量审核文档，每个文档经历自动化审核工作流，高优先级文档需要人工审批后完成。

### 6.2 核心概念

| 概念 | 说明 |
| --- | --- |
| `NodeConfig[I, O]` | 配置：`Name` 节点名、`InnerTask` 内部 Graph/Workflow、`MaxConcurrency` 并发度、`InnerCompileOptions` 内部编译选项 |
| `MaxConcurrency` | `0` = 顺序执行；`>0` = 最多并行 N 个任务（第一个任务在主协程执行） |
| `WithInnerOptions` | 请求时选项，传递给每个内部任务调用（如 `WithCallbacks` 进度追踪） |
| `NodeInterruptState` | 中断时保存的状态：原始输入、已完成结果、被中断的索引 |
| 内部 checkpoint | `batchBridgeStore` 按索引隔离各子任务的 checkpoint（`batch_0`、`batch_1`...） |
| 地址段 | `AppendAddressSegment(AddressSegmentBatchProcess, index)` 为每个子任务生成唯一中断地址 |

### 6.3 文件结构

```
batch/
├── batch/
│   ├── types.go    # NodeConfig、NodeInterruptState、地址段类型等定义
│   ├── options.go  # 批量调用选项（WithInnerOptions）
│   ├── store.go    # 内部 checkpoint 存储（按索引隔离）
│   └── node.go     # BatchNode 核心实现
├── main.go         # 7 个场景演示
└── README.md       # 使用说明
```

### 6.4 处理流程

```mermaid
flowchart TD
    A["输入 []ReviewRequest"] --> B{中断恢复?}
    B -->|"否（首次运行）"| C["处理全部输入, 编译内部 Workflow"]
    B -->|"是（恢复）"| D["从 NodeInterruptState 还原输入与已完成结果<br/>仅重跑被中断的任务"]

    C --> E{"MaxConcurrency"}
    D --> E
    E -->|"0"| F["顺序执行子任务"]
    E -->|">0"| G["信号量并发执行 ≤N 个"]

    F --> H["收集结果 channel"]
    G --> H
    H --> I{结果分类}
    I -->|"普通错误"| J["返回第一个错误"]
    I -->|"中断错误"| K["CompositeInterrupt 打包状态 + 中断信息"]
    I -->|"成功"| L["写入 outputs[index]"]
    K --> M["调用方 ExtractInterruptInfo → 人工决策 → BatchResumeWithData 恢复"]
    J --> N["返回错误"]
    L --> O["输出 []ReviewResult"]
```

### 6.5 中断与恢复流程

```mermaid
sequenceDiagram
    participant App as 调用方
    participant BN as BatchNode
    participant WF as 内部 Workflow

    rect rgb(240, 245, 255)
        Note over App,WF: 首次调用
        App->>BN: Invoke(ctx, inputs)
        BN->>WF: 子任务 {DOC-001, 高优先}
        WF-->>BN: compose.Interrupt(等待人工审批)
        BN->>App: CompositeInterrupt(含全部中断 + 状态)
        App->>App: ExtractInterruptInfo → 准备审批决定
    end

    rect rgb(255, 250, 240)
        Note over App,WF: 恢复调用
        App->>BN: Invoke(resumeCtx, nil)<br/>(BatchResumeWithData 携带决策)
        BN->>BN: 还原 NodeInterruptState<br/>仅重跑被中断的任务
        BN->>WF: 子任务 {DOC-001} 带审批决定
        WF-->>BN: 返回审批结果
        BN-->>App: 完整 []ReviewResult<br/>(已完成的直接复用)
    end
```

**关键 API：** `GetInterruptState`、`GetResumeContext`、`compose.Interrupt`、`CompositeInterrupt`、`ExtractInterruptInfo`、`BatchResumeWithData`、`WithCheckPointID`、`WithCheckPointStore`。

### 6.6 场景清单（`batch/main.go`）

| 场景 | 演示内容 |
| --- | --- |
| 1 | 基本顺序处理（`MaxConcurrency: 0`） |
| 2 | 并发处理（`MaxConcurrency: 3`） |
| 3 | 编译选项（`InnerCompileOptions` 设置内部工作流名称） |
| 4 | 调用选项（`WithInnerOptions` + 回调监控） |
| 5 | 普通错误处理（返回第一个错误） |
| 6 | 中断与恢复（人工审批高优先级文档） |
| 7 | 父级 Graph + Reduce（`preprocess → batch_review → reduce` 汇总报告） |

---

## 7. 总结与选型建议

```mermaid
flowchart TD
    Start[选择编排模式] --> Q1{流程是否线性固定?}
    Q1 -->|"是"| Chain
    Q1 -->|"否"| Q2{是否需要精确的<br/>字段级数据处理?}
    Q2 -->|"是"| Workflow
    Q2 -->|"否"| Q3{是否需要分支/循环/State/工具?}
    Q3 -->|"是"| Graph
    Q3 -->|"否"| Chain

    Q4{需要批量处理多个输入?} -->|"是"| Batch
    Q4 -->|"否"| Start
    Batch -->|"内部任务"| InnerTask{用 Graph 还是 Workflow?}
```

- **Chain**：逻辑简单、追求开发效率的一串处理，用链式 API 快速搭好。
- **Graph**：智能体、工具调用、循环迭代、状态共享等复杂控制流，用自由图。
- **Workflow**：数据分发/汇总明确（输入结构体 → 多节点分路处理 → 合并输出）或多输入源节点，用字段映射。
- **Batch**：需要对一批输入执行同一个内嵌 Graph/Workflow，且要考虑并发、批级监控或人工在环，用 BatchNode。

> 通用范式：**Chain 是 Graph 的语法糖（编译后即 Graph）**；Graph/Workflow 都可作为节点嵌套进更大的编排；BatchNode 则负责"把一个编排重复跑 N 次"。