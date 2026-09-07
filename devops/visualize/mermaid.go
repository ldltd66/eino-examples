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

/*
 * 文件功能说明（visualize/mermaid.go）
 *
 * 本文件属于 eino devops 可视化示例中的 visualize 包，提供一个 MermaidGenerator
 * 生成器：它实现 Eino 的图编译回调（compose.GraphCompileCallback），在每次图编译
 * 完成后，根据编译阶段生成的 GraphInfo 元数据，自动产出对应的 Mermaid 图表文本。
 *
 * 核心能力：
 *  1. 支持 Graph / Chain / Workflow 三类 Eino 组件的可视化；
 *  2. 支持嵌套结构：被当作节点内嵌的图/链/工作流会渲染为 Mermaid 子图（subgraph）；
 *  3. 支持工作流语义化边：对 control+data（控制+数据）、control-only（仅控制）、
 *     data-only（仅数据）三种边使用不同样式的箭头区分；
 *  4. 支持分支（Branch）渲染：将分支判断点画成菱形（diamond）决策节点；
 *  5. 输出形式灵活：
 *     - 写入传入的 io.Writer；
 *     - 自动写出 Markdown 文件（```mermaid``` 代码块包裹）；
 *     - 可选地进一步生成 PNG/SVG 图片（优先使用系统安装的 mermaid-cli「mmdc」，
 *       否则回退到基于 Chromedp 的无头浏览器渲染；图片格式由输出扩展名决定，支持 PNG 与 SVG）。
 *
 * 使用方式见 MermaidGenerator 类型上的英文注释，简要示例如下：
 *
 *	gen := visualize.NewMermaidGenerator("")           // 自动写出 .md 文件到当前目录
 *	_, _ = g.Compile(ctx,
 *		compose.WithGraphCompileCallbacks(gen),
 *		compose.WithGraphName("MyGraph"),
 *	)
 */

package visualize

import (
	"context"       // context：用于 Chromedp 无头浏览器启动上下文
	"fmt"           // fmt：格式化字符串（构建 Mermaid 文本片段、标签等）
	"io"            // io：生成器输出 target（io.Writer）的接口
	"os"            // os：读写文件、获取当前工作目录
	"os/exec"       // os/exec：调用外部命令（mermaid-cli「mmdc」）
	"path/filepath" // path/filepath：拼接输出文件路径、获取扩展名
	"sort"          // sort：对节点/边进行排序，保证输出确定性
	"strings"       // strings：字符串拼接/替换/编码辅助

	// chromedp：无头 Chrome 自动化库，当系统没有 mmdc 时用它渲染 Mermaid 为图片
	"github.com/chromedp/chromedp"
	// compose：Eino 组合核心包，提供 GraphInfo 元数据与 GraphCompileCallback 回调接口
	"github.com/cloudwego/eino/compose"
)

// MermaidGenerator renders a Mermaid diagram from a compiled Eino graph (Graph/Chain/Workflow).
//
// MermaidGenerator 负责将一个“已经编译完成的”Eino 图（Graph/Chain/Workflow）
// 转换为对应的 Mermaid 图表文本，是 Eino 图可视化链路中的核心类型。
// 它通过实现 compose.GraphCompileCallback（即 OnFinish 方法）挂接到图编译流程中：
// 图编译完成后，OnFinish 会拿到 compile 阶段生成的 GraphInfo 元数据并完成渲染。
//
// Core concepts and mapping:
// - Nodes: labeled with their key and component type. Lambda nodes use rounded shapes.
// - Special nodes: START/END are rendered with safe IDs (start_node/end_node) to avoid Mermaid keyword conflicts.
// - SubGraphs: nested Graph/Chain/Workflow are rendered as Mermaid sub-graphs with their component type in the title.
// - Edges:
//   - In general graphs/chains: a single solid arrow (-->), representing standard control+data execution.
//   - In workflows (workflowStyle=true): edges are distinguished by semantics:
//   - control+data:  normal arrow with label "control+data" ("-- control+data -->")
//   - control-only:  bold arrow with label "control-only" ("== control-only ==>")
//   - data-only:     dotted arrow with label "data-only" ("-. data-only .->")
//     Branch decision diamonds and their incoming/outgoing edges are treated as control-only in workflows.
//
// 核心概念与 Mermaid 映射关系（中文说明）：
//   - 节点（Nodes）：每个节点用“节点名 + 组件类型”作为标签；Lambda（函数）节点
//     渲染为圆角形状（(...)），其他节点渲染为方括号形状（[...]）。
//   - 特殊节点（START/END）：使用安全的 ID（start_node / end_node）渲染，
//     避免与 Mermaid 的保留关键字 end 冲突。
//   - 子图（SubGraphs）：被嵌入的 Graph/Chain/Workflow 渲染为 Mermaid 子图，
//     并在标题中标注其组件类型（如 "node_2 (Graph)"）。
//   - 边（Edges）：
//   - 普通图/链：使用单一实线箭头（-->），代表标准的“控制+数据”流执行；
//   - 工作流（workflowStyle=true）：按语义区分三种边——
//   - control+data（控制+数据）：普通箭头 + 标签 "control+data"（-- control+data -->）；
//   - control-only（仅控制）：粗箭头 + 标签 "control-only"（== control-only ==>）；
//   - data-only（仅数据）：虚线箭头 + 标签 "data-only"（-. data-only .->）。
//     分支（Branch）的判断菱形及其入边/出边在工作流中一律按 control-only 渲染。
//
// Usage:
//
//	buf := &bytes.Buffer{}
//	gen := visualize.NewMermaidGenerator(buf)                // for Graph/Chain
//	// or
//	gen := visualize.NewMermaidGeneratorWorkflow(buf)        // for Workflow with labeled edges
//	_, _ = g.Compile(ctx, compose.WithGraphCompileCallbacks(gen), compose.WithGraphName("MyGraph"))
//	// Write to a Markdown file:
//	md := "```mermaid\n" + buf.String() + "\n```\n"
//	_ = os.WriteFile("my_graph.md", []byte(md), 0644)
//
// 字段说明：
//   - w：io.Writer，当 autoWrite=false 时，渲染结果会写入该 writer；
//   - workflowStyle：是否开启工作流样式（按语义区分边样式）。默认未开启；
//   - autoWrite：自动写文件模式（通过 NewMermaidGenerator 创建时为 true）；
//   - outDir：输出目录，为空时取当前工作目录；
//   - baseName：输出文件名前缀（不含扩展名），为空时取图名或默认值 "topology"；
//   - makeImages：是否同时尝试生成 PNG 图片。
//
// 注意：本类型的 w/workflowStyle/baseName 等字段通常只在需要精细控制输出文件、
// 维度或样式时由上层代码直接构造并赋值，示例代码中可通过 NewMermaidGenerator
// 创建默认实例后按需整体使用。
type MermaidGenerator struct {
	w             io.Writer // 输出 writer：当 autoWrite=false 时接收渲染结果
	workflowStyle bool      // 是否使用工作流样式（语义化区分边）
	autoWrite     bool      // 是否自动写出 Markdown / PNG 文件（而不是写进 writer）
	outDir        string    // 输出目录（为空时回退到当前工作目录）
	baseName      string    // 输出文件名前缀（不含扩展名），用于 md/mmd/png
	makeImages    bool      // 是否额外渲染 PNG 图片
}

// NewMermaidGenerator creates a generator that auto-writes Markdown and attempts PNG/SVG generation.
// If dir is empty, current working directory is used. File name is derived from graph name or defaults to "topology".
//
// NewMermaidGenerator 创建一个“自动写文件”模式的 Mermaid 生成器。
// 它会在图编译完成后自动把 Mermaid 文本写入 Markdown 文件（以 ```mermaid``` 代码块包裹），
// 并尝试生成 PNG/SVG 图片（优先用系统安装的 mermaid-cli「mmdc」，否则回退到 Chromedp 自定义渲染）。
//
// 参数：
//   - dir：输出目录。传空字符串时，使用当前工作目录作为输出目录。
//
// 返回值：
//   - *MermaidGenerator：配置好 autoWrite=true、makeImages=true 的生成器实例。
func NewMermaidGenerator(dir string) *MermaidGenerator {
	// 构造自动写入模式：outDir 使用调用方传入的目录；makeImages=true 表示还要渲染图片
	return &MermaidGenerator{autoWrite: true, outDir: dir, makeImages: true}
}

// OnFinish is the compile callback entrypoint invoked by Eino after graph compilation.
// It reads the compile-time GraphInfo and writes a complete Mermaid diagram to the writer.
//
// OnFinish 是 Eino 图编译完成后的回调入口，由图编译流程自动调用。
// 它读取编译阶段生成的 GraphInfo（包含节点、边、分支等信息），并委托给
// generate 生成完整的 Mermaid 图表。
//
// 参数：
//   - _：上下文。本实现未使用该参数。
//   - info：编译阶段生成的图元数据（节点、边、分支、图名等）。
func (m *MermaidGenerator) OnFinish(_ context.Context, info *compose.GraphInfo) {
	// 委托 generate 处理整个生成流程
	m.generate(info)
}

// generate orchestrates diagram construction by delegating to renderGraph.
// The top-level direction is TD (top-down) for readability and consistency.
//
// generate 负责统筹整张 Mermaid 图的构建：
//  1. 推断是否使用“工作流样式（workflow style）”——即按语义区分边样式；
//  2. 以 "graph TD"（自顶向下）为方向，委托 renderGraph 渲染节点/边/分支；
//  3. 按输出模式决定结果去向：
//     - 若 m.w 非空且处于“非自动写文件”模式，则把结果写入 writer；
//     - 否则自动写出 Markdown 文件，并在 makeImages=true 时额外生成 PNG 图片。
//
// 参数：
//   - info：编译阶段生成的图元数据。
func (m *MermaidGenerator) generate(info *compose.GraphInfo) {
	// 第 1 步：推断工作流样式。
	// 若未显式开启 workflowStyle，则根据“是否存在仅控制（control-only）的边”来推断：
	// 只有当边集中存在控制边但不在数据边集合中时，才认定为工作流。
	isWorkflow := m.workflowStyle
	if !isWorkflow {
		// 快速判断：总控制变数大于数据边数，说明存在“纯控制”边 -> 工作流
		if len(info.Edges) > len(info.DataEdges) {
			isWorkflow = true
		}

		// 逐条进一步校验：每个起点都必须同时有数据边，且每条控制边
		// 都能在数据边集合中找到匹配项；否则即为工作流。
		if !isWorkflow {
			for from, edges := range info.Edges {
				dataEdges, ok := info.DataEdges[from]
				// 该起点没有对应的数据边 -> 说明存在纯控制边
				if !ok {
					isWorkflow = true
					break
				}

				// 控制边数量与数据边数量不一致 -> 纯控制/纯数据边存在
				if len(edges) != len(dataEdges) {
					isWorkflow = true
					break
				}

				// 逐条在数据边中查找：找不到匹配 -> 是纯控制边
				for i := range edges {
					edge := edges[i]
					found := false
					for _, dEdge := range dataEdges {
						if dEdge == edge {
							found = true
							break
						}
					}
					if !found {
						isWorkflow = true
						break
					}
				}
			}
		}
	}

	// 第 2 步：构造 Mermaid 文本。
	// "graph TD" 表示自上而下的有向图，便于阅读且风格统一；空行后开始渲染各元素。
	sb := &strings.Builder{}
	sb.WriteString("graph TD\n")
	// 顶层调用 renderGraph，无前缀、缩进层级为 1。
	m.renderGraph(sb, info, "", 1, isWorkflow)

	// 第 3 步：输出。
	// 非自动写文件模式：将结果写入外部传入的 writer（如 bytes.Buffer）。
	if m.w != nil && !m.autoWrite {
		_, _ = fmt.Fprint(m.w, sb.String())
		return
	}

	// 自动写文件模式：确定输出目录。
	dir := m.outDir
	if dir == "" {
		// 未指定目录时回退到当前工作目录
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		} else {
			dir = "."
		}
	}

	// 确定输出文件名（不含扩展名）：优先用 baseName，其次用图名（清洗后），
	// 最后回退到默认值 "topology"。
	name := m.baseName
	if name == "" {
		if len(info.Name) > 0 {
			name = sanitize(info.Name)
		} else {
			name = "topology"
		}
	}

	// 写出 Markdown 文件：用 ```mermaid``` 代码块包裹，兼容 GitHub 等平台预览。
	mdPath := filepath.Join(dir, name+".md")
	content := sb.String()
	_ = os.WriteFile(mdPath, []byte("```mermaid\n"+content+"\n```"), 0o644)

	// 可选：额外渲染 PNG 图片。
	// 步骤为：先写 .mmd（纯 Mermaid 源码）文件，再交给 renderImage 转 PNG，
	// 完毕后删除临时 .mmd 文件（图片渲染器不同、文件后缀固定为 .mmd）。
	if m.makeImages {
		mmdPath := filepath.Join(dir, name+".mmd")
		_ = os.WriteFile(mmdPath, []byte(content), 0o644)
		m.renderImage(mmdPath, filepath.Join(dir, name+".png"))
		_ = os.Remove(mmdPath)
	}
}

// renderGraph builds a Mermaid diagram section for the given GraphInfo.
// It:
// 1) Collects and sorts node keys for deterministic output
// 2) Renders nodes (including nested sub-graphs)
// 3) Renders control/data edges with workflow-aware styles
// 4) Renders branches with decision diamonds and proper edge types
//
// renderGraph 为给定的 GraphInfo 生成一段 Mermaid 图表（当前层级）。
// 它是整个渲染的核心递归函数：
//  1. 收集所有节点键并排序，保证输出顺序确定（便于 diff 与稳定复现）；
//  2. 渲染节点（普通节点 / 内嵌子图中的节点）；
//  3. 渲染控制边与数据边，并根据工作流样式选择不同箭头的语义区分；
//  4. 渲染分支：为每个分支引入一个菱形“决策节点”，并连接其入边/出边。
//
// 参数：
//   - sb：结果写入的字符串构建器，所有 Mermaid 文本都追加到此。
//   - info：当前层级的图元数据。
//   - prefix：节点 ID 前缀。渲染子图时用父图节点 ID + "_" 作为前缀，保证
//     嵌套图中的节点 ID 全局唯一，避免重名冲突。
//   - indentLevel：当前层级采用的缩进层级数（每层两个空格），用于生成可读性好的文本。
//   - style：是否为工作流样式。true 时对边按语义（control+data / control-only /
//     data-only）使用不同箭头，false 时全部使用统一的 --> / -.-> 箭头。
func (m *MermaidGenerator) renderGraph(sb *strings.Builder, info *compose.GraphInfo, prefix string, indentLevel int, style bool) {
	// 缩进字符串：每个层级缩进两个空格，让生成的 Mermaid 结构更清晰
	indent := strings.Repeat("  ", indentLevel)

	// 收集所有节点：遍历 info.Nodes、info.Edges、info.Branches，
	// 把出现的所有节点键（包括边两端与分支目的端）统一放进 allNodes 集合。
	allNodes := make(map[string]bool)
	for k := range info.Nodes {
		allNodes[k] = true
	}
	// 控制边两端的起点与终点也视为节点
	for start, ends := range info.Edges {
		allNodes[start] = true
		for _, end := range ends {
			allNodes[end] = true
		}
	}
	// 分支起点与每个分支的所有目标节点也视为节点
	for start, branches := range info.Branches {
		allNodes[start] = true
		for _, branch := range branches {
			endNodes := branch.GetEndNode()
			for end := range endNodes {
				allNodes[end] = true
			}
		}
	}

	// 将节点键按字典序排序，保证每次生成的 Mermaid 文本顺序一致（确定性输出）。
	nodes := make([]string, 0, len(allNodes))
	for k := range allNodes {
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)

	// ==================== 渲染节点 ====================
	for _, nodeKey := range nodes {
		// 计算该节点在当前层级下的唯一 Mermaid ID
		nodeID := m.nodeID(prefix, nodeKey)

		// 情况一：该节点存在于 info.Nodes 中，说明它是真实组件节点（或嵌套图节点）。
		if nodeInfo, ok := info.Nodes[nodeKey]; ok {
			// 子图（Subgraph）：若该节点带有 GraphInfo，说明它是一个被嵌入的图/链/工作流。
			if nodeInfo.GraphInfo != nil {
				// 根据组件类型决定子图标题的后缀，方便阅读时区分类型
				subgraphLabel := nodeKey
				switch nodeInfo.Component {
				case compose.ComponentOfChain:
					subgraphLabel = fmt.Sprintf("%s (Chain)", nodeKey)
				case compose.ComponentOfWorkflow:
					subgraphLabel = fmt.Sprintf("%s (Workflow)", nodeKey)
				case compose.ComponentOfGraph:
					subgraphLabel = fmt.Sprintf("%s (Graph)", nodeKey)
				}
				// 输出 subgraph 开始标记（带标题）
				_, _ = fmt.Fprintf(sb, "%ssubgraph %s [\"%s\"]\n", indent, nodeID, subgraphLabel)

				// 决定子图内部的边样式：
				//   - Workflow 子图强制使用工作流样式；
				//   - 显式的 Graph/Chain 子图不套用工作流样式，保持统一的简单箭头，
				//     （注释原文：for explicit Graph/Chain sub-graphs, do not apply workflow styling）
				//   - 其他情况继承父图样式。TODO: 此处 switch 未覆盖的其他组件类型保持父图样式。
				childStyle := style
				switch nodeInfo.Component {
				case compose.ComponentOfWorkflow:
					childStyle = true
				case compose.ComponentOfGraph, compose.ComponentOfChain:
					childStyle = false
				}
				// 递归渲染子图内部：子图节点的 ID 都加上 nodeID + "_" 前缀，避免与外部节点重名；
				// 缩进层级 +1，让子图内容相对父层多缩进一级。
				m.renderGraph(sb, nodeInfo.GraphInfo, nodeID+"_", indentLevel+1, childStyle)

				// 输出 subgraph 结束标记
				_, _ = fmt.Fprintf(sb, "%send\n", indent)
			} else {
				// 普通节点（Regular Node）：根据组件类型选择形状。
				// 默认使用方括号 [...]；Lambda（函数）节点使用圆括号 (...)。
				shapeStart, shapeEnd := "[", "]"
				if nodeInfo.Component == compose.ComponentOfLambda {
					shapeStart, shapeEnd = "(", ")"
				}

				// 节点标签 = 节点名 + <br/> + 组件类型，便于在图上直接看到类型信息
				label := fmt.Sprintf("%s<br/>(%s)", nodeKey, nodeInfo.Component)
				_, _ = fmt.Fprintf(sb, "%s%s%s\"%s\"%s\n", indent, nodeID, shapeStart, label, shapeEnd)
			}
		} else if nodeKey == compose.START || nodeKey == compose.END {
			// 情况二：特殊节点 START / END。
			// 使用安全 ID（start_node / end_node）渲染，避免与 Mermaid 的
			// 保留关键字 'end' 冲突（注释原文：avoid reserved keyword conflict with 'end'）。
			var safeID string
			if nodeKey == compose.START {
				safeID = m.nodeID(prefix, "start_node")
			} else {
				safeID = m.nodeID(prefix, "end_node")
			}
			// 圆角标签形状 ([...]) 表示开始/结束圆
			_, _ = fmt.Fprintf(sb, "%s%s([%s])\n", indent, safeID, nodeKey)
		}
	}

	// ==================== 渲染控制边（Control Edges） ====================
	// 先对起点进行排序，保证输出确定性
	startNodes := make([]string, 0, len(info.Edges))
	for k := range info.Edges {
		startNodes = append(startNodes, k)
	}
	sort.Strings(startNodes)

	for _, start := range startNodes {
		ends := info.Edges[start]
		for _, end := range ends {
			// 计算边的两个端点的 ID；START/END 需要使用安全 ID
			startID := m.nodeID(prefix, start)
			endID := m.nodeID(prefix, end)
			if start == compose.START {
				startID = m.nodeID(prefix, "start_node")
			}
			if end == compose.END {
				endID = m.nodeID(prefix, "end_node")
			}

			// 判断该控制边是否同时是数据边（即有数据流动）：
			// 在 DataEdges 中查找当前 end，找到则说明这条边同时承载了控制与数据。
			hasData := false
			if des, ok := info.DataEdges[start]; ok {
				for _, de := range des {
					if de == end {
						hasData = true
						break
					}
				}
			}

			// 按样式输出边：
			//   - style=true（工作流样式）：区分 “control+data” 与 “control-only”；
			//   - style=false（普通样式）：统一使用简单实线箭头 -->。
			if style {
				if hasData {
					_, _ = fmt.Fprintf(sb, "%s%s -- control+data --> %s\n", indent, startID, endID)
				} else {
					_, _ = fmt.Fprintf(sb, "%s%s == control-only ==> %s\n", indent, startID, endID)
				}
			} else {
				_, _ = fmt.Fprintf(sb, "%s%s --> %s\n", indent, startID, endID)
			}
		}
	}

	// ==================== 渲染数据边（Data Edges） ====================
	// 仅渲染那些与“控制边”不同的数据边；若一条边已在控制边中体现，
	// 则说明它是“控制+数据”边，已在上面以 control+data 表达，无需重复渲染。
	dataStartNodes := make([]string, 0, len(info.DataEdges))
	for k := range info.DataEdges {
		dataStartNodes = append(dataStartNodes, k)
	}
	sort.Strings(dataStartNodes)

	for _, start := range dataStartNodes {
		ends := info.DataEdges[start]
		for _, end := range ends {
			// 检查这条数据边是否同时已作为控制边存在
			alreadyExists := false
			for _, controlEnd := range info.Edges[start] {
				if controlEnd == end {
					alreadyExists = true
					break
				}
			}
			// 只有“纯数据边”（没有对应控制边）才需要单独渲染
			if !alreadyExists {
				startID := m.nodeID(prefix, start)
				endID := m.nodeID(prefix, end)
				if start == compose.START {
					startID = m.nodeID(prefix, "start_node")
				}
				if end == compose.END {
					endID = m.nodeID(prefix, "end_node")
				}
				if style {
					// 工作流样式：虚线 + “data-only” 标签
					_, _ = fmt.Fprintf(sb, "%s%s -. data-only .-> %s\n", indent, startID, endID)
				} else {
					// 普通样式：简单虚线箭头
					_, _ = fmt.Fprintf(sb, "%s%s -.-> %s\n", indent, startID, endID)
				}
			}
		}
	}

	// ==================== 渲染分支（Branches） ====================
	branchStarts := make([]string, 0, len(info.Branches))
	for k := range info.Branches {
		branchStarts = append(branchStarts, k)
	}
	sort.Strings(branchStarts)

	for _, start := range branchStarts {
		branches := info.Branches[start]
		for i, branch := range branches {
			// 分支决策节点（菱形）可视化思路（保留原注释）：
			// info.Branches 的映射为 startNode -> []GraphBranch，
			// 同一个起点通常会有一组分支条件。
			// 这里在起点与各目标节点之间插入一个 “decision”(分支判断) 菱形：
			//   起点 --> 菱形{branch} --> 各目标节点
			// 若同一节点有多个分支，通过下标 i 保证菱形 ID 唯一。

			// 生成决策节点 ID：<起点ID>_branch_<下标>，保证同起点多分支互不冲突
			decisionID := fmt.Sprintf("%s_branch_%d", m.nodeID(prefix, start), i)
			// 渲染菱形决策节点，标签固定为 "branch"（表示这是一个分支判断点）
			_, _ = fmt.Fprintf(sb, "%s%s{\"%s\"}\n", indent, decisionID, "branch")
			// 起点的 ID（START 使用安全 ID）
			startID := m.nodeID(prefix, start)
			if start == compose.START {
				startID = m.nodeID(prefix, "start_node")
			}
			// 起点 --> 决策节点：工作流样式视为 control-only（==>），否则用 -->。
			if style {
				_, _ = fmt.Fprintf(sb, "%s%s ==> %s\n", indent, startID, decisionID)
			} else {
				_, _ = fmt.Fprintf(sb, "%s%s --> %s\n", indent, startID, decisionID)
			}

			// 获取并排序该分支的所有目标节点（分支可能的走向），保证输出确定性
			endNodesMap := branch.GetEndNode()
			endNodes := make([]string, 0, len(endNodesMap))
			for k := range endNodesMap {
				endNodes = append(endNodes, k)
			}
			sort.Strings(endNodes)

			// 决策节点 --> 每个目标节点（END 使用安全 ID）
			for _, end := range endNodes {
				endID := m.nodeID(prefix, end)
				if end == compose.END {
					endID = m.nodeID(prefix, "end_node")
				}
				if style {
					_, _ = fmt.Fprintf(sb, "%s%s ==> %s\n", indent, decisionID, endID)
				} else {
					_, _ = fmt.Fprintf(sb, "%s%s --> %s\n", indent, decisionID, endID)
				}
			}
		}
	}
}

// nodeID sanitizes a node key to be a valid Mermaid identifier, and adds a caller-provided prefix
// to ensure uniqueness when rendering nested graphs.
// nodeID sanitizes a node key to be a valid Mermaid identifier, and adds a caller-provided prefix
// to ensure uniqueness when rendering nested graphs.
//
// nodeID 把节点键清洗为合法的 Mermaid 标识符，并叠加调用方传入的前缀。
// 清洗规则：将键中的空格（" "）和连字符（"-"）统一替换为下划线（"_"）。
// 前缀（prefix）用于保证嵌套图中不同层级的节点 ID 全局唯一。
//
// 参数：
//   - prefix：节点 ID 前缀（渲染子图时为父节点 ID + "_"）。
//   - key：原始节点键（如节点名或 START/END）。注意：START/END 的透传由调用方处理，
//     本函数只做通用清洗。
//
// 返回值：
//   - string：拼接了前缀并清洗后的合法 Mermaid 节点 ID。
func (m *MermaidGenerator) nodeID(prefix, key string) string {
	// 清洗 key 使其可作为 Mermaid ID 使用：处理空格与连字符两个常见非法字符
	safeKey := strings.ReplaceAll(key, " ", "_")
	safeKey = strings.ReplaceAll(safeKey, "-", "_")
	// 前接 prefix，返回最终节点 ID
	return prefix + safeKey
}

// renderImage 把 Mermaid 源码（.mmd 文件）渲染为图片文件。
//
// 渲染优先级：
//  1. 优先使用 mermaid-cli（命令 mmdc，需系统安装：npm install -g @mermaid-js/mermaid-cli）；
//  2. 若系统未安装 mmdc，则回退到基于 Chromedp（无头浏览器）的自定义渲染
//     （renderWithChromedp），利用 HTML 页面中的 Mermaid.js 实时渲染截图。
//
// 参数：
//   - input：输入文件路径（Mermaid 源码，通常为 .mmd）。
//   - output：输出文件路径（如 .png / .svg，由扩展名决定渲染方式）。
func (m *MermaidGenerator) renderImage(input, output string) {
	// 检查系统中是否存在 mmdc 可执行文件
	if _, err := exec.LookPath("mmdc"); err != nil {
		// mmdc 不存在 -> 回退到 Chromedp 渲染。
		// 先读取 .mmd 源码，再调用 renderWithChromedp 渲染到 output。
		data, rErr := os.ReadFile(input)
		if rErr != nil {
			return
		}
		// 忽略渲染错误（best-effort），函数直接返回
		_ = renderWithChromedp(string(data), output)
		return
	}

	// mmdc 存在：直接调用命令行 mmdc -i <input> -o <output> 完成渲染
	cmd := exec.Command("mmdc", "-i", input, "-o", output)
	_ = cmd.Run()
}

// sanitize 把字符串清洗为可安全用作文件名的形式。
//
// 清洗规则：
//  1. 去除首尾空白（TrimSpace）；
//  2. 将空格、"/"、"\" 统一替换为下划线（"_"），避免在文件名中出现不合法字符。
//
// 参数：
//   - s：需要清洗的原始字符串（通常是图名）。
//
// 返回值：
//   - string：清洗后可用于文件名的安全字符串。
func sanitize(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	return s
}

// renderWithChromedp 使用 Chromedp（无头 Chrome）把 Mermaid 源码渲染为图片。
//
// 渲染流程：
//  1. 用 buildMermaidHTML 把 Mermaid 源码封装为一个完整的 HTML 页面；
//  2. 启动一个 Chromedp 上下文（后台启动 Chrome/Chromium）；
//  3. 根据输出文件扩展名选择渲染方式：
//     - ".png"：导航到 data URL 页面，等待 #container svg 渲染完成后截图保存；
//     - ".svg"：等待 svg 渲染完成后抓取其外 HTML（OuterHTML）并保存为文件；
//     - 其他扩展名：不支持，直接返回 nil（不报错）。
//
// 参数：
//   - mermaidCode：Mermaid 图表源码。
//   - output：输出图片文件路径（扩展名决定渲染成 PNG 还是 SVG）。
//
// 返回值：
//   - error：无错误返回 nil；发生导航/等待/截图/写文件失败时返回对应错误。
func renderWithChromedp(mermaidCode, output string) error {
	// 把 Mermaid 源码包装成可加载的 HTML 页面
	html := buildMermaidHTML(mermaidCode)

	// 创建 Chromedp 的执行上下文（后台自动启动 Chrome 实例）
	ctx, cancel := chromedp.NewContext(context.Background())
	defer cancel() // 渲染完成后关闭 Chrome

	var err error
	// 根据输出文件扩展名转换为小写后分发处理
	ext := strings.ToLower(filepath.Ext(output))
	switch ext {
	case ".png":
		// PNG：导航到内置 HTML（编码为 data URL），并截图 svg 节点
		var buf []byte
		err = chromedp.Run(ctx,
			chromedp.Navigate("data:text/html,"+urlEncode(html)),
			// 等待 Mermaid.js 把 #container 下的 svg 渲染出来
			chromedp.WaitVisible(`#container svg`, chromedp.ByQuery),
			// 对可见的 svg 节点截图，得到 PNG 字节流
			chromedp.Screenshot(`#container svg`, &buf, chromedp.NodeVisible, chromedp.ByQuery),
		)
		// 渲染成功后把截图写入文件
		if err == nil {
			err = os.WriteFile(output, buf, 0o644)
		}
	case ".svg":
		// SVG：导航并抓取 svg 节点的完整 HTML（含 svg 标签）
		var svg string
		err = chromedp.Run(ctx,
			chromedp.Navigate("data:text/html,"+urlEncode(html)),
			chromedp.WaitVisible(`#container svg`, chromedp.ByQuery),
			chromedp.OuterHTML(`#container svg`, &svg, chromedp.ByQuery),
		)
		// 把抓到的 SVG 文本写入文件
		if err == nil {
			err = os.WriteFile(output, []byte(svg), 0o644)
		}
	default:
		// 不支持的扩展名：静默忽略，返回 nil（best-effort 设计）
		return nil
	}
	return err
}

// buildMermaidHTML 把 Mermaid 源码封装为一个自包含的 HTML 文档。
//
// 页面中通过 unpkg CDN 引入 Mermaid.js v10，并配置 startOnLoad:true，
// 即页面加载完成后自动解析 class="mermaid" 的容器并完成绘制。
// 图中的 #container div 是后续 Chromedp 定位/截图的目标元素。
//
// 参数：
//   - code：Mermaid 图表源码（会被嵌入 <div id="container" class="mermaid"> 中）。
//
// 返回值：
//   - string：完整的 HTML 文档字符串。
func buildMermaidHTML(code string) string {
	return `<!doctype html>
<html>
<head>
  <meta charset="utf-8">
  <script src="https://unpkg.com/mermaid@10/dist/mermaid.min.js"></script>
  <style>body{margin:0;padding:20px;background:#fff}</style>
  <script>mermaid.initialize({startOnLoad:true});</script>
</head>
<body>
  <div id="container" class="mermaid">` + code + `</div>
</body>
</html>`
}

// urlEncode 对字符串做“最小化的”百分号编码（percent-encoding），仅用于 data URL。
//
// 只编码四个在 data URL 中会导致解析出错的关键字符：
//   - %  -> %25
//   - #  -> %23
//   - 换行符 \n -> %0A
//   - 回车符 \r -> %0D
//
// 这是一种轻量实现：仅为把 HTML 嵌入 data:text/html 而设计，不需要完整 URL 编码。
//
// 参数：
//   - s：需要编码的原始字符串（如 HTML 文档）。
//
// 返回值：
//   - string：完成上述替换后的字符串。
func urlEncode(s string) string {
	r := strings.NewReplacer("%", "%25", "#", "%23", "\n", "%0A", "\r", "%0D")
	return r.Replace(s)
}
