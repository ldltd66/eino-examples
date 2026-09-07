/*
 * Copyright 2026 CloudWeGo Authors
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

// 本文件实现了基于 compose.Workflow 的 RAG（检索增强生成）工具。
// 该工具接收文件路径和问题，通过"加载文件 → 分块 → 并行评分 → 过滤 → 合成回答"
// 五步工作流从文档中检索相关内容并生成带引用的答案。
// 评分节点使用 BatchNode 并行调用 ChatModel 为每个文本块打分（最大并发数 5）。
//
// 工作流通过字段映射把用户问题共享给不相邻的节点（score、answer），
// 无需在中间的每个输出类型中逐层传递该问题；结构示意如下：
//
//	START{FilePath, Question}
//	  │ (data via WithNoDirectDependency)──────────────────────────────────────────┐
//	  ▼                                                                            │ Question
//	[load]  os.ReadFile → []*schema.Document                                       │
//	  ▼                                                                            │
//	[chunk] paragraph splitter → []*schema.Document                               │
//	  ▼  Chunks ─────────────────────────────────────────────────────────────► [score]
//	                                                                               │ []scoredChunk
//	                                                                               ▼
//	                                                                           [filter]  top-k
//	                                                                               │ TopK (may be empty)
//	                                                                               ▼
//	                                                                           [answer] ◄─ Question (START)
//	                                                                    (synthesize or not_found inline)
//	                                                                               │
//	                                                                              END
package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/cloudwego/eino-examples/adk/common/tool/graphtool"
	"github.com/cloudwego/eino-examples/compose/batch/batch"
	"github.com/cloudwego/eino-examples/quickstart/chatwitheino/msgops"
)

// Input 是工具调用的参数结构体。其 JSON 标签由 utils.InferTool 使用，
// 用于自动生成工具的 JSON-Schema 参数定义。
type Input struct {
	FilePath string `json:"file_path" jsonschema:"description=Absolute path to the uploaded document file"`
	Question string `json:"question"  jsonschema:"description=The question to answer from the document"`
}

// Output 是工具返回的结构化结果。
type Output struct {
	Answer  string   `json:"answer"`
	Sources []string `json:"sources"` // 用于生成答案的关键摘录
}

// scoreTask 是输入到内层 BatchNode 工作流的单一分块任务数据。
type scoreTask struct {
	Text     string
	Question string
}

// scoredChunk 是内层 BatchNode 工作流产出的单一分块评分结果。
type scoredChunk struct {
	Text    string
	Score   int    // 0–10 分，与问题的相关度
	Excerpt string // 该分块中最相关的句子或短语
}

// scoreIn 是外层 "score" 节点的输入。由字段映射从两个来源拼装而成：
//   - Chunks: "chunk" 节点的完整输出（[]*schema.Document）
//   - Question: START（Input）的 Question 字段
type scoreIn struct {
	Chunks   []*schema.Document
	Question string
}

// synthIn 是 "synthesize" 节点的输入。由字段映射从两个来源拼装而成：
//   - TopK: "filter" 节点的完整输出（[]scoredChunk）
//   - Question: START（Input）的 Question 字段
type synthIn struct {
	TopK     []scoredChunk
	Question string
}

// BuildTool 构造基于 RAG 工作流的 answer_from_document 工具。
// 通过 graphtool.NewInvokableGraphTool 把工作流编译为可调用工具，
// 支持通过内置检查点存储进行中断/恢复。
func BuildTool[M adk.MessageType](ctx context.Context, cm model.BaseModel[M]) (tool.BaseTool, error) {
	wf := buildWorkflow(cm)
	return graphtool.NewInvokableGraphTool[Input, Output](
		wf,
		"answer_from_document",
		"Search a large uploaded document for content relevant to a question and synthesize a "+
			"cited answer from the most relevant passages. "+
			"Use this instead of read_file when the document may be too large to fit in context.",
	)
}

// buildWorkflow 构建 RAG 的 compose.Workflow（未编译）。
// graphtool.NewInvokableGraphTool 会在每次调用时对其编译。
func buildWorkflow[M adk.MessageType](cm model.BaseModel[M]) *compose.Workflow[Input, Output] {
	scoreWF := newScoreWorkflow(cm)
	scorer := batch.NewBatchNode(&batch.NodeConfig[scoreTask, scoredChunk]{
		Name:           "ChunkScorer",
		InnerTask:      scoreWF,
		MaxConcurrency: 5,
	})

	wf := compose.NewWorkflow[Input, Output]()

	// load: 从磁盘读取文件，产出一篇 Document。
	wf.AddLambdaNode("load", compose.InvokableLambda(
		func(ctx context.Context, in Input) ([]*schema.Document, error) {
			data, err := os.ReadFile(in.FilePath)
			if err != nil {
				return nil, fmt.Errorf("read %q: %w", in.FilePath, err)
			}
			return []*schema.Document{{Content: string(data)}}, nil
		},
	)).AddInput(compose.START)

	// chunk: 把每篇文档切成约 800 字符的小块。
	wf.AddLambdaNode("chunk", compose.InvokableLambda(
		func(ctx context.Context, docs []*schema.Document) ([]*schema.Document, error) {
			var out []*schema.Document
			for _, d := range docs {
				out = append(out, splitIntoChunks(d.Content, 800)...)
			}
			return out, nil
		},
	)).AddInput("load")

	// score: 通过 BatchNode 并行地对每个文本块与问题打分。
	// Chunks 来自 "chunk" 节点；Question 直接来自 START。
	// 两者都用 WithNoDirectDependency，因为执行顺序已由
	// 直达边 START→load→chunk→score 确定。
	wf.AddLambdaNode("score", compose.InvokableLambda(
		func(ctx context.Context, in scoreIn) ([]scoredChunk, error) {
			tasks := make([]scoreTask, len(in.Chunks))
			for i, c := range in.Chunks {
				tasks[i] = scoreTask{Text: c.Content, Question: in.Question}
			}
			return scorer.Invoke(ctx, tasks)
		},
	)).
		AddInputWithOptions("chunk",
			[]*compose.FieldMapping{compose.ToField("Chunks")},
			compose.WithNoDirectDependency()).
		AddInputWithOptions(compose.START,
			[]*compose.FieldMapping{compose.MapFields("Question", "Question")},
			compose.WithNoDirectDependency())

	// filter: 按分数降序排序，保留最高 3 个且分数 ≥ 3 的文本块。
	wf.AddLambdaNode("filter", compose.InvokableLambda(
		func(ctx context.Context, scored []scoredChunk) ([]scoredChunk, error) {
			sort.Slice(scored, func(i, j int) bool {
				return scored[i].Score > scored[j].Score
			})
			const maxK = 3
			var top []scoredChunk
			for _, c := range scored {
				if c.Score < 3 {
					break
				}
				top = append(top, c)
				if len(top) == maxK {
					break
				}
			}
			return top, nil
		},
	)).AddInput("score")

	// answer: 由 top-k 文本块合成回答；为空时返回"未找到相关内容"。
	// TopK 来自 "filter" 节点；Question 直接来自 START。
	// 两者都用 WithNoDirectDependency："filter" 通过其直达边控制执行顺序。
	wf.AddLambdaNode("answer", compose.InvokableLambda(
		func(ctx context.Context, in synthIn) (Output, error) {
			if len(in.TopK) == 0 {
				return Output{
					Answer: fmt.Sprintf("No relevant content found in the document for: %q", in.Question),
				}, nil
			}
			return synthesize(ctx, cm, in)
		},
	)).
		AddInputWithOptions("filter",
			[]*compose.FieldMapping{compose.ToField("TopK")},
			compose.WithNoDirectDependency()).
		AddInputWithOptions(compose.START,
			[]*compose.FieldMapping{compose.MapFields("Question", "Question")},
			compose.WithNoDirectDependency())

	// END 从 answer 节点接收输出。
	wf.End().
		AddInput("answer")

	return wf
}

// newScoreWorkflow 构建用于每个 BatchNode 任务的单节点内部工作流。
// 它刻意保持简单：并行性由 BatchNode 提供，而非这张内部图。
func newScoreWorkflow[M adk.MessageType](cm model.BaseModel[M]) *compose.Workflow[scoreTask, scoredChunk] {
	wf := compose.NewWorkflow[scoreTask, scoredChunk]()
	wf.AddLambdaNode("score_chunk", compose.InvokableLambda(
		func(ctx context.Context, t scoreTask) (scoredChunk, error) {
			return scoreOneChunk(ctx, cm, t)
		},
	)).AddInput(compose.START)
	wf.End().AddInput("score_chunk")
	return wf
}

// scoreOneChunk 让模型对单个分块与问题的相关度打分（0–10），
// 并提取最相关的摘录。解析错误统一按 0 分处理，
// 从而保证不规范的 JSON 响应也不会中断流水线。
func scoreOneChunk[M adk.MessageType](ctx context.Context, cm model.BaseModel[M], t scoreTask) (scoredChunk, error) {
	prompt := fmt.Sprintf(`Rate how relevant the following text chunk is to the question.

Question: %s

Chunk:
%s

Reply with JSON only — no explanation, no markdown fences:
{"score": <0-10>, "excerpt": "<most relevant sentence or phrase, empty string if score is 0>"}

Score guide: 0=completely irrelevant, 3=tangentially related, 7=clearly relevant, 10=directly answers the question.`,
		t.Question, t.Text)

	resp, err := cm.Generate(ctx, []M{msgops.NewUser[M](prompt)})
	if err != nil {
		// 将模型错误视为与问题无关，而不是中止整个批次
		return scoredChunk{Text: t.Text, Score: 0}, nil
	}

	content := strings.TrimSpace(msgops.Text(resp))
	// 去掉可选的 Markdown 代码块包裹标记
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var sr struct {
		Score   int    `json:"score"`
		Excerpt string `json:"excerpt"`
	}
	if err := json.Unmarshal([]byte(content), &sr); err != nil {
		return scoredChunk{Text: t.Text, Score: 0}, nil
	}
	return scoredChunk{Text: t.Text, Score: sr.Score, Excerpt: sr.Excerpt}, nil
}

// synthesize 依据 top-k 分块拼接提示词，并生成带引用的回答。
func synthesize[M adk.MessageType](ctx context.Context, cm model.BaseModel[M], in synthIn) (Output, error) {
	var sb strings.Builder
	sb.WriteString("Answer the following question using only the provided document excerpts.\n\n")
	sb.WriteString("Question: ")
	sb.WriteString(in.Question)
	sb.WriteString("\n\nDocument excerpts:\n")

	sources := make([]string, len(in.TopK))
	for i, c := range in.TopK {
		excerpt := c.Excerpt
		if excerpt == "" {
			excerpt = c.Text
		}
		sources[i] = excerpt
		fmt.Fprintf(&sb, "[%d] %s\n\n", i+1, excerpt)
	}
	sb.WriteString("Provide a clear, concise answer. Cite excerpt numbers like [1] when referencing sources.")

	resp, err := cm.Generate(ctx, []M{msgops.NewUser[M](sb.String())})
	if err != nil {
		return Output{}, fmt.Errorf("synthesize: %w", err)
	}
	return Output{Answer: msgops.Text(resp), Sources: sources}, nil
}

// splitIntoChunks 将文本切分为不超过 chunkSize 字符的分块，
// 优先按段落边界（\n\n）切分，其次按换行符切分。
func splitIntoChunks(text string, chunkSize int) []*schema.Document {
	var chunks []*schema.Document
	var buf strings.Builder

	flush := func() {
		s := strings.TrimSpace(buf.String())
		if s != "" {
			chunks = append(chunks, &schema.Document{Content: s})
		}
		buf.Reset()
	}

	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if buf.Len()+len(para)+2 > chunkSize && buf.Len() > 0 {
			flush()
		}
		// 段落本身超过 chunkSize：按行切分
		if len(para) > chunkSize {
			for _, line := range strings.Split(para, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if buf.Len()+len(line)+1 > chunkSize && buf.Len() > 0 {
					flush()
				}
				if buf.Len() > 0 {
					buf.WriteByte('\n')
				}
				buf.WriteString(line)
			}
		} else {
			if buf.Len() > 0 {
				buf.WriteString("\n\n")
			}
			buf.WriteString(para)
		}
	}
	flush()
	return chunks
}
