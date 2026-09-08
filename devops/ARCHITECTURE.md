# DevOps 调试与可视化工具架构

## 一、DevOps 工具是什么

`devops` 是 Eino 生态中面向开发、调试与可视化的一组配套工具示例，它围绕 Eino 的**组合组件模型**（`compose` 包中的 Chain / Graph / Workflow）提供两大能力：

1. **Debug（调试）**：基于 `github.com/cloudwego/eino-ext/devops` 提供的 `eino dev` 本地调试服务器，让开发者可以在浏览器中**交互式地查看、注入输入并单步调试**已注册的 Chain、Graph 等组件，观测每个节点的输入/输出与执行轨迹。
2. **Visualize（可视化）**：提供一个 `MermaidGenerator`，它实现 Eino 的**图编译回调**（`compose.GraphCompileCallback`），在每次编译完成后自动把图的拓扑元数据（`GraphInfo`）渲染为 **Mermaid 图表**（.md / .png / .svg），供文档、代码评审与汇报使用。

一句话总结：**Debug 用于"运行时看得见"，Visualize 用于"编译期画得出"**，两者从不同阶段帮助开发者理解和排查 Eino 应用。

---

## 二、目录结构说明

```
devops/
├── ARCHITECTURE.md              # 本文档：DevOps 工具架构说明
├── debug/                       # 调试工具示例（eino dev 服务器）
│   ├── main.go                  # 程序入口：初始化调试服务器并注册各类示例组件
│   ├── chain/
│   │   └── chain.go             # 简单链（Chain）示例
│   └── graph/
│       ├── graph.go             # 简单图（Graph）与 map[string]any 输入图示例
│       └── state_graph.go       # 带本地状态（Local State）的图示例
└── visualize/
    └── mermaid.go               # Mermaid 图生成器 MermaidGenerator 的实现
```

### 关键依赖

| 依赖包 | 用途 |
| --- | --- |
| `github.com/cloudwego/eino-ext/devops` | `eino dev` 调试服务器的核心能力包 |
| `github.com/cloudwego/eino/compose` | 构建 Chain/Graph/Workflow 的编排核心包，提供 `GraphInfo` 与 `GraphCompileCallback` |
| `github.com/cloudwego/eino-ext/callbacks/cozeloop` + `github.com/coze-dev/cozeloop-go` | 可选的 CozeLoop 在线追踪上报（Trace） |
| `github.com/chromedp/chromedp` | 无头浏览器渲染 Mermaid 图片的回退方案 |

---

## 三、Debug 调试工具（eino dev 服务器）

### 3.1 工作原理

`eino dev` 是通过 `devops.Init(ctx)` 启动的一个本地调试服务器。它会收集应用在**运行时注册**的 Chain / Graph 等组件，并通过回调机制捕获其执行事件，最终在浏览器调试界面中呈现：

- 每个注册组件的**拓扑结构**（节点、边的连接关系）；
- 组件的**输入框**（可注入自定义输入来触发执行）；
- 每个节点的**输入 / 输出**与执行顺序。

### 3.2 启动流程（debug/main.go）

1. **（可选）配置 CozeLoop 在线追踪**：从环境变量 `COZELOOP_API_TOKEN` 与 `COZELOOP_WORKSPACE_ID` 读取凭据，二者同时非空时才创建 CozeLoop 客户端，并把其回调 Handler 追加到 Eino 全局回调（`callbacks.AppendGlobalHandlers`），将每次执行轨迹上报到 CozeLoop 平台。若未配置则自动跳过，不影响本地调试。
2. **初始化调试服务器**：调用 `devops.Init(ctx)` 启动 `eino dev` 服务，成功后即可在浏览器访问调试页面。
3. **注册示例组件**（供调试服务器展示与调用）：
   - `chain.RegisterSimpleChain` —— 简单链（Chain）；
   - `graph.RegisterSimpleGraph` —— 简单图（Graph，含嵌套子图）；
   - `graph.RegisterSimpleStateGraph` —— 带本地状态（State）的图；
   - `graph.RegisterAnyInputGraph` —— 输入类型为 `map[string]any` 的图。
4. **阻塞等退出信号**：监听 `SIGINT` / `SIGTERM`，保证调试服务器持续运行，直到用户主动终止。

### 3.3 示例组件要点

| 示例 | 拓扑 | 演示重点 |
| --- | --- | --- |
| `chain.go` | `c1 -> c2` | 最基础的链式串联，节点间输入输出自动传递 |
| `graph.go` - `RegisterSimpleGraph` | `START -> node_1 -> node_2(子图) -> node_3 -> END` | "图中有图"：子图作为节点嵌套（`AddGraphNode`），调试界面以层级方式查看 |
| `graph.go` - `RegisterAnyInputGraph` | `START -> node_1 -> node_2 -> END` | 图入口接收 `map[string]any`，节点内按具体类型（string/int）分支处理 |
| `state_graph.go` | `START -> node_1 -> node_2 -> node_3 -> END` | 通过 `WithGenLocalState` 构造本地状态，`WithStatePreHandler` 在节点执行前读写共享状态，演示节点间数据累积 |

### 3.4 关于 `map[string]any` 输入的调试提示

当图的输入类型为 `map[string]any` 时，在 `eino dev` 调试插件的输入框中，需要**显式声明每个 `any` 值的具体 Go 类型**，插件才能正确反序列化。示例：

```json
{
  "name":  { "_value": "alice", "_eino_go_type": "string" },
  "score": { "_value": "99",    "_eino_go_type": "int"    }
}
```

---

## 四、Visualize 可视化工具（Mermaid 图生成）

### 4.1 工作原理

`visualize/mermaid.go` 中的 `MermaidGenerator` 实现 `compose.GraphCompileCallback` 接口（即 `OnFinish` 方法）。**图的编译流程完成后**，Eino 会自动调用 `OnFinish`，并把编译阶段生成的 `GraphInfo`（节点、边、分支、图名等元数据）传入；生成器据此渲染出对应的 Mermaid 文本。

```go
gen := visualize.NewMermaidGenerator("")   // 自动写出 .md 文件到当前目录
_, _ = g.Compile(ctx,
    compose.WithGraphCompileCallbacks(gen),
    compose.WithGraphName("MyGraph"),
)
```

### 4.2 核心能力

- **支持组件类型**：Graph / Chain / Workflow 三类组件均可可视化；
- **嵌套结构**：被当作节点内嵌的图/链/工作流渲染为 Mermaid **子图（subgraph）**，并在标题中标注组件类型（如 `node_2 (Graph)`）；
- **工作流语义化边**：`workflowStyle` 下，按边的语义使用不同箭头区分：
  - `control+data`（控制+数据）：普通箭头 `-- control+data -->`
  - `control-only`（仅控制）：粗箭头 `== control-only ==>`
  - `data-only`（仅数据）：虚线箭头 `-. data-only .->`
  - 是否启用工作流样式的推断逻辑见 `generate()`：当存在"仅控制边"时自动切换；
- **分支（Branch）渲染**：将分支判断点画成**菱形（diamond）决策节点**，并把 `start -> 分支 -> 各目标节点` 连接起来，同一节点多个分支通过下标保证菱形 ID 唯一；
- **确定性输出**：节点、边、分支均按键排序后再渲染，保证每次生成的文本一致，便于 diff 与稳定复现；
- **特殊节点处理**：`START` / `END` 使用安全 ID（`start_node` / `end_node`），避免与 Mermaid 保留关键字 `end` 冲突；
- **节点形状**：Lambda（函数）节点用圆角形状 `(...)`，其他节点用方括号 `[...]`，标签为"节点名 + 组件类型"。

### 4.3 输出形式

`MermaidGenerator` 支持两种输出模式：

1. **写入 io.Writer**（非自动写文件模式）：结果直接写入调用方提供的 `w`（如 `bytes.Buffer`）。
2. **自动写文件模式**（`NewMermaidGenerator` 创建，`autoWrite=true`）：
   - 写出 **Markdown 文件**（`<name>.md`，用 ```mermaid``` 代码块包裹，兼容 GitHub 预览）；
   - 同时尝试渲染 **PNG / SVG 图片**（`makeImages=true`）。

图片渲染的**优先级与回退机制**（`renderImage`）：

1. 优先使用系统安装的 **mermaid-cli**（命令 `mmdc`，安装方式：`npm install -g @mermaid-js/mermaid-cli`）；
2. 若系统没有 `mmdc`，则回退到基于 **Chromedp（无头 Chrome）** 的自定义渲染：将 Mermaid 源码嵌入 HTML 页面（通过 CDN 引入 Mermaid.js v10），等待 `#container svg` 渲染完成后截图（PNG）或抓取 SVG 文本（`.svg`）；
3. 图片格式由输出文件扩展名决定，仅支持 `png` 与 `svg`。

### 4.4 生成器结构（MermaidGenerator 字段）

| 字段 | 说明 |
| --- | --- |
| `w` | 输出 writer；`autoWrite=false` 时接收渲染结果 |
| `workflowStyle` | 是否强制使用工作流样式（语义化区分边） |
| `autoWrite` | 是否自动写 Markdown / 图片文件 |
| `outDir` | 输出目录，为空时回退到当前工作目录 |
| `baseName` | 输出文件名前缀（不含扩展名），为空时取图名清洗结果或默认 `topology` |
| `makeImages` | 是否额外渲染 PNG（SVG）图片 |

---

## 五、使用方法和配置

### 5.1 调试工具（eino dev）

1. 在代码中调用 `devops.Init(ctx)` 初始化调试服务器，并注册要调试的组件；
2. `go run ./devops/debug` 启动应用；
3. 打开浏览器访问 `eino dev` 提供的本地调试页面，交互式调试各个组件。

**可选配置（在线追踪）**：

| 环境变量 | 说明 |
| --- | --- |
| `COZELOOP_API_TOKEN` | CozeLoop 平台 API Token（https://loop.coze.cn） |
| `COZELOOP_WORKSPACE_ID` | CozeLoop 工作空间 ID |

二者同时配置后才启用 CozeLoop 追踪；未配置则仅使用本地调试能力。

### 5.2 可视化工具（Mermaid）

```go
import "github.com/cloudwego/eino-examples/devops/visualize"

// 方式一：自动写文件（Markdown + PNG）
gen := visualize.NewMermaidGenerator("output_dir")       // dir 为空时使用当前目录

// 方式二：写入 io.Writer（适合 Graph / Chain）
// buf := &bytes.Buffer{}
// gen := visualize.NewMermaidGenerator(buf)

// 编译时挂接生成器
r, err := g.Compile(ctx,
    compose.WithGraphCompileCallbacks(gen),
    compose.WithGraphName("MyGraph"),
)
```

**图片渲染依赖（可选）**：

- 推荐安装 mermaid-cli：`npm install -g @mermaid-js/mermaid-cli`（使用 `mmdc` 命令）；
- 未安装时自动使用 Chromedp 无头浏览器渲染（需要本机有 Chrome/Chromium）。

---

## 六、集成到 Agent 开发的流程

DevOps 工具在真实 Agent 项目中通常**以非侵入方式接入**，即在编译 Agent 的"图"时挂接可视化回调，或在开发阶段启动调试服务器。下面以 `flow/agent/react` 为例说明标准流程：

### 6.1 可视化集成（推荐：非关键路径）

```go
// 导出 Agent 内部图结构并生成 Mermaid 拓扑图（仅用于可视化，失败不影响主流程）
{
    anyG, opts := rAgent.ExportGraph()
    gen := visualize.NewMermaidGenerator("flow/agent/react")   // 输出到指定目录
    g := compose.NewGraph[[]*schema.Message, *schema.Message]()
    _ = g.AddGraphNode("react_agent", anyG, opts...)
    _ = g.AddEdge(compose.START, "react_agent")
    _ = g.AddEdge("react_agent", compose.END)
    _, _ = g.Compile(context.Background(), compose.WithGraphCompileCallbacks(gen))
}
```

要点：

- 使用 Agent 的 `ExportGraph()` 导出内部图，再包一层外层图并注册 `MermaidGenerator`，即可得到**完整 Agent 拓扑**（含子图，子图内有模型调用、工具等节点）；
- 这段逻辑放在"非关键路径"上（用 `{}` 独立作用域包裹），即使可视化失败也不影响 Agent 正常运行；
- 同样的模式也出现在 `compose/chain`、`compose/graph/simple`、`compose/workflow/4_control_only_branch`、`flow/agent/multiagent/*` 等示例中。

### 6.2 调试集成（开发阶段）

- 在开发/联调阶段，于应用入口调用 `devops.Init(ctx)` 并注册要调试的 Chain/Graph；
- 结合 `callbacks.AppendGlobalHandlers(...)` 注入自定义回调（如 `LoggerCallback` 打印各节点输入输出，CozeLoop Handler 上报执行轨迹）；
- 通过浏览器调试界面注入输入、观察每个节点的输入输出，快速定位问题。

### 6.3 推荐的开发闭环

```
1. 构建 Agent（Graph/Chain/Workflow）
        │
        ▼
2. 编译时挂接 visualize.NewMermaidGenerator  ──► 自动产出 Mermaid 拓扑图（.md/.png/.svg）
        │                                             用于代码评审 / 文档 / 汇报
        ▼
3. 运行时启动 eino dev 调试服务器（devops.Init）
        │
        ▼
4. 浏览器中交互式注入输入、观察各节点输入输出（Debug）
        │
        ▼
5. 定位问题后迭代修改，重新编译/调试，循环往复
```

---

## 七、总结

- **Debug 与 Visualize 分工明确**：Debug 侧重"运行时观测"，Visualize 侧重"编译期产物"，二者互补，共同构成 Eino 的 DevOps 配套能力。
- **耦合度低、接入简单**：调试只需一行 `devops.Init` + 组件注册；可视化只需在 `Compile` 时传入 `WithGraphCompileCallbacks`，对业务代码零侵入。
- **示例即模板**：`debug/` 展示了 Chain、Graph、嵌套子图、状态图、`map[string]any` 输入等典型形态；`visualize/` 展示了 Mermaid 生成的完整能力，可直接复用到任何 Eino 项目中。