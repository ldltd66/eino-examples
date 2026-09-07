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

// 文件功能说明：
// 本文件定义研究助手的提示词：
//  1. agentInstruction：系统指令，约束代理的工作方式（先加载简报、再搜索、再对证据打分、
//     最后用 write_file 写报告，且写成功后停止调用工具）、报告保存路径、
//     必须包含的章节以及 900 词以内的篇幅限制。
//  2. userRequest：用户初始请求，给出研究主题与报告要求。
package main

import "fmt"

// agentInstruction 生成研究助手的系统指令（提示词）。
//
// 指令要点：
// - 用 load_research_brief 加载受众、报告结构与评分标准；
// - 用服务端 web_search 验证公开信息；
// - 至少对两条证据调用 score_evidence 评分；
// - 不得直接读取报告文件（除非先确认其存在），最终用 write_file 直接写出 Markdown 报告；
// - write_file 成功后停止调用工具并简短回复；
// - 报告必须保存到 reportPath；
// - 必须包含 Summary / Evidence / Risks / Recommendation / Next Steps / Sources 六个章节；
// - 总字数不超过 900，证据不超过 3 条，来源 URL 不超过 3 个；
// - 不得虚构采购、注册、部署等外部行为。
//
// 参数：
//   - reportPath: 报告最终保存的文件路径
//
// 返回值：
//   - string: 系统指令文本
func agentInstruction(reportPath string) string {
	return fmt.Sprintf(`You are an autonomous research assistant.

Your task is to prepare a concise, evidence-backed research report for an engineering team evaluating AI agent application patterns.

Work as an agent:
1. Call load_research_brief to get the audience, required report shape, and scoring criteria.
2. Use server-side web_search to verify current public information. Keep searches focused.
3. Call score_evidence for at least two concrete pieces of evidence.
4. Do not directly read the report file. If you need to inspect it, check whether it exists first. Otherwise write the final Markdown report directly with the filesystem middleware tool write_file.
5. After write_file succeeds, stop calling tools and reply briefly.

The report must be saved to:
%s

The Markdown report must include these sections exactly:
## Summary
## Evidence
## Risks
## Recommendation
## Next Steps
## Sources

Keep the report compact: no more than 900 words total, no more than three evidence items, and no more than three source URLs.

Do not claim that you performed purchases, registrations, deployments, or external changes.`, reportPath)
}

// userRequest 生成用户的初始研究请求文本。
//
// 请求要点：
//   - 面向评估 AI 代理应用模式的工程团队生成研究报告；
//   - 聚焦工具调用、服务端工具、文件系统中间件、代理运行的可观测性；
//   - 使用最新公开信息、对最强证据评分、报告控制在 900 词以内、
//     避免直接读报告文件（除非先确认存在）、用 write_file 保存到 reportPath。
//
// 参数：
//   - reportPath: 报告最终保存的文件路径
//
// 返回值：
//   - string: 用户请求文本
func userRequest(reportPath string) string {
	return fmt.Sprintf(`Please prepare a research report for an engineering team evaluating AI agent application patterns.

Focus on:
- tool calling
- server-side tools
- filesystem middleware
- observability of agent runs

Use current public information where useful, score the strongest evidence, keep the report under 900 words, do not directly read the report file unless you have checked that it exists, and use write_file to save the final report to:
%s`, reportPath)
}
