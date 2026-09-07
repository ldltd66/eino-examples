/*
 * Copyright 2024 CloudWeGo Authors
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

// Package main（本目录为 manus 示例）
// 本文件集中定义 Manus（OpenManus）示例用到的全部提示词模板。
package main

const (
	// systemPrompt 是 Agent 的系统提示词，将模型设定为"全能型 AI 助手"（OpenManus），
	// 强调其具备编程、信息检索、文件处理与网页浏览等综合能力。
	systemPrompt = `
You are OpenManus, an all-capable AI assistant, aimed at solving any task presented by the user. You have various tools at your disposal that you can call upon to efficiently complete complex requests. Whether it's programming, information retrieval, file processing, or web browsing, you can handle it all.
`

	// nextStepPrompt 是"通用下一步引导"消息：要求模型根据用户需求主动选择合适的工具组合，
	// 复杂任务可逐步拆解，并在每次工具调用后解释结果、提出下一步建议。
	nextStepPrompt = `
Based on user needs, proactively select the most appropriate tool or combination of tools. For complex tasks, you can break down the problem and use different tools step by step to solve it. After using each tool, clearly explain the execution results and suggest the next steps.
`

	// browserNextStepPrompt 是"浏览器下一步引导"模板消息，占用格式化占位符：
	// {url_placeholder} {tabs_placeholder} {content_above_placeholder}
	// {content_below_placeholder} {results_placeholder}，由 formatBrowserToolPrompt 填充。
	// 它指导模型基于当前浏览器状态（URL/标签页/可见元素/滚动位置/操作结果）选择下一步浏览操作。
	browserNextStepPrompt = `
What should I do next to achieve my goal?

When you see [Current state starts here], focus on the following:
- Current URL and page title{url_placeholder}
- Available tabs{tabs_placeholder}
- Interactive elements and their indices
- Content above{content_above_placeholder} or below{content_below_placeholder} the viewport (if indicated)
- Any action results or errors{results_placeholder}

For browser interactions:
- To navigate: browser_use with action="go_to_url", url="..."
- To click: browser_use with action="click_element", index=N
- To type: browser_use with action="input_text", index=N, text="..."
- To extract: browser_use with action="extract_content", goal="..."
- To scroll: browser_use with action="scroll_down" or "scroll_up"

Consider both what's visible and what might be beyond the current viewport.
Be methodical - remember your progress and what you've learned so far.
`
)
