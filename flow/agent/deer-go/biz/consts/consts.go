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

// Package consts 集中定义 Deer-Go 多 Agent 应用中使用的常量：
// 各 Agent 的节点名称，以及人机交互（Human feedback）的选项值。
package consts

// ==================================== Agent Name ====================================
// 多 Agent 图中各节点（Agent）的名称常量，同时用作图的 Goto 字段取值与 DriveTo 的目标。
const (
	Coordinator            = "coordinator"             // 协调器：理解用户需求，选择专家 Agent 或分配任务
	Planner                = "planner"                 // 规划器：生成任务执行计划，支持迭代修正
	Reporter               = "reporter"                // 报告器：汇总多来源信息生成最终报告
	Researcher             = "researcher"              // 研究员：负责调研/内联搜索类任务
	Coder                  = "coder"                   // 程序员：负责代码生成/修改类任务
	ResearchTeam           = "research_team"           // 研究团队：由多个研究员组成的并行子图
	BackgroundInvestigator = "background_investigator" // 背景调查员：负责内联的深度调查
	Human                  = "human_feedback"          // 人机反馈节点：需要用户确认/修改计划时中断
)

// ==================================== Human Option ====================================
// 人机交互节点处理用户反馈后写入 state 的选项值。
const (
	EditPlan   = "edit_plan" // 用户选择修改计划
	AcceptPlan = "accepted"  // 用户接受计划
)
