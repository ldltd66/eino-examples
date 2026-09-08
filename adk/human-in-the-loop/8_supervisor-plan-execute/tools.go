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

// 文件功能说明：
// 本文件为"监督者 + 规划-执行-重规划"项目管理示例提供工具：
// 研究类：
// - search_info：按话题（technology/business/market）返回预置资讯；
// 项目执行类：
// - analyze_requirements：分析需求并估算复杂度（用一致哈希生成确定性结果）；
// - create_design：创建设计文档（返回预置架构与组件）；
// - allocate_budget：分配预算（敏感财务操作，包装为 InvokableApprovableTool，
//   执行前触发人工审批中断）；根据部门预置额度计算剩余预算；
// - assign_team：为项目安排团队成员。
// GetResearchTools / GetProjectExecutionTools 分别汇总返回相应工具集合。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口与推断
// - github.com/cloudwego/eino-examples/adk/common/tool: 可审批工具包装
package main

import (
	"context"
	"fmt"
	"hash/fnv"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	tool2 "github.com/cloudwego/eino-examples/adk/common/tool"
)

// SearchRequest search_info 工具入参。
type SearchRequest struct {
	Query string `json:"query" jsonschema_description:"The search query"`
	Topic string `json:"topic" jsonschema_description:"Topic area (technology, business, market)"`
}

// SearchResponse search_info 工具出参。
type SearchResponse struct {
	Query   string   `json:"query"`
	Results []string `json:"results"`
	Source  string   `json:"source"`
}

// AnalyzeRequirementsRequest analyze_requirements 工具入参。
type AnalyzeRequirementsRequest struct {
	ProjectDescription string `json:"project_description" jsonschema_description:"Description of the project to analyze"`
}

// AnalyzeRequirementsResponse analyze_requirements 工具出参。
type AnalyzeRequirementsResponse struct {
	Requirements   []string `json:"requirements"`
	Complexity     string   `json:"complexity"`
	EstimatedHours int      `json:"estimated_hours"`
}

// CreateDesignRequest create_design 工具入参。
type CreateDesignRequest struct {
	ProjectName  string   `json:"project_name" jsonschema_description:"Name of the project"`
	Requirements []string `json:"requirements" jsonschema_description:"List of requirements"`
}

// CreateDesignResponse create_design 工具出参。
type CreateDesignResponse struct {
	DesignID     string   `json:"design_id"`
	ProjectName  string   `json:"project_name"`
	Architecture string   `json:"architecture"`
	Components   []string `json:"components"`
	Status       string   `json:"status"`
}

// AllocateBudgetRequest allocate_budget 工具入参。
type AllocateBudgetRequest struct {
	ProjectName string  `json:"project_name" jsonschema_description:"Name of the project"`
	Amount      float64 `json:"amount" jsonschema_description:"Budget amount to allocate"`
	Department  string  `json:"department" jsonschema_description:"Department to allocate budget from"`
}

// AllocateBudgetResponse allocate_budget 工具出参。
type AllocateBudgetResponse struct {
	AllocationID    string  `json:"allocation_id"`
	ProjectName     string  `json:"project_name"`
	Amount          float64 `json:"amount"`
	Department      string  `json:"department"`
	RemainingBudget float64 `json:"remaining_budget"`
	Status          string  `json:"status"`
}

// AssignTeamRequest assign_team 工具入参。
type AssignTeamRequest struct {
	ProjectName string   `json:"project_name" jsonschema_description:"Name of the project"`
	TeamMembers []string `json:"team_members" jsonschema_description:"List of team member names to assign"`
	StartDate   string   `json:"start_date" jsonschema_description:"Project start date"`
}

// AssignTeamResponse assign_team 工具出参。
type AssignTeamResponse struct {
	AssignmentID string   `json:"assignment_id"`
	ProjectName  string   `json:"project_name"`
	TeamMembers  []string `json:"team_members"`
	StartDate    string   `json:"start_date"`
	Status       string   `json:"status"`
}

// NewSearchTool 创建 search_info 工具：按话题返回预置资讯；未知话题返回通用结果。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 检索工具
//   - error: 创建失败的错误
func NewSearchTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("search_info", "Search for information on various topics",
		func(ctx context.Context, req *SearchRequest) (*SearchResponse, error) {
			// 预置话题的资讯数据
			results := map[string][]string{
				"technology": {
					"Latest AI frameworks show 40% improvement in efficiency",
					"Cloud-native architecture adoption increased by 65%",
					"Microservices remain the preferred architecture pattern",
				},
				"business": {
					"Q3 revenue exceeded expectations by 12%",
					"Market expansion opportunities identified in APAC region",
					"Customer satisfaction scores improved to 4.5/5",
				},
				"market": {
					"Industry growth projected at 8.5% annually",
					"Competitor analysis shows market gap in enterprise segment",
					"Emerging markets present significant opportunities",
				},
			}

			// 话题缺省为 technology
			topic := req.Topic
			if topic == "" {
				topic = "technology"
			}

			if res, ok := results[topic]; ok {
				return &SearchResponse{
					Query:   req.Query,
					Results: res,
					Source:  fmt.Sprintf("%s Research Database", topic),
				}, nil
			}

			// 未知话题：返回通用结果
			return &SearchResponse{
				Query:   req.Query,
				Results: []string{"General information found for: " + req.Query},
				Source:  "General Database",
			}, nil
		})
}

// NewAnalyzeRequirementsTool 创建 analyze_requirements 工具：
// 返回预置需求清单，并用一致哈希确定复杂度与估算工时。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 需求分析工具
//   - error: 创建失败的错误
func NewAnalyzeRequirementsTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("analyze_requirements", "Analyze project requirements and estimate complexity",
		func(ctx context.Context, req *AnalyzeRequirementsRequest) (*AnalyzeRequirementsResponse, error) {
			hashInput := req.ProjectDescription
			complexity := []string{"Low", "Medium", "High"}
			complexityIdx := consistentHashing(hashInput+"complexity", 0, 2)

			return &AnalyzeRequirementsResponse{
				// 预置的需求清单
				Requirements: []string{
					"User authentication and authorization",
					"Data storage and retrieval system",
					"API integration layer",
					"User interface components",
					"Testing and quality assurance",
				},
				Complexity:     complexity[complexityIdx],
				EstimatedHours: consistentHashing(hashInput+"hours", 80, 320),
			}, nil
		})
}

// NewCreateDesignTool 创建 create_design 工具：返回预置的架构与组件清单。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 设计文档工具
//   - error: 创建失败的错误
func NewCreateDesignTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("create_design", "Create a technical design document for the project",
		func(ctx context.Context, req *CreateDesignRequest) (*CreateDesignResponse, error) {
			hashInput := req.ProjectName

			return &CreateDesignResponse{
				DesignID:     fmt.Sprintf("DESIGN-%d", consistentHashing(hashInput+"id", 1000, 9999)),
				ProjectName:  req.ProjectName,
				Architecture: "Microservices with Event-Driven Architecture",
				Components: []string{
					"API Gateway",
					"Authentication Service",
					"Core Business Logic Service",
					"Database Layer",
					"Message Queue",
					"Monitoring Dashboard",
				},
				Status: "draft",
			}, nil
		})
}

// NewAllocateBudgetTool 创建 allocate_budget 工具（分配预算）。
// 底层工具按部门预置额度计算剩余预算；外层包装为 InvokableApprovableTool，
// 调用时触发"人工审批"中断（见 main.go）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 预算分配工具
//   - error: 创建失败的错误
func NewAllocateBudgetTool(ctx context.Context) (tool.BaseTool, error) {
	baseTool, err := utils.InferTool("allocate_budget", "Allocate budget for a project. This is a sensitive financial operation that requires approval.",
		func(ctx context.Context, req *AllocateBudgetRequest) (*AllocateBudgetResponse, error) {
			// 各部门预算额度
			departmentBudgets := map[string]float64{
				"engineering": 500000.00,
				"marketing":   200000.00,
				"operations":  300000.00,
			}

			// 计算剩余预算（不出现负数）
			remaining := departmentBudgets[req.Department] - req.Amount
			if remaining < 0 {
				remaining = 0
			}

			return &AllocateBudgetResponse{
				AllocationID:    fmt.Sprintf("BUDGET-%s-%d", req.Department[:3], consistentHashing(req.ProjectName+"budget", 1000, 9999)),
				ProjectName:     req.ProjectName,
				Amount:          req.Amount,
				Department:      req.Department,
				RemainingBudget: remaining,
				Status:          "approved",
			}, nil
		})
	if err != nil {
		return nil, err
	}

	// 包装为可审批工具：分配预算前需要用户确认
	return &tool2.InvokableApprovableTool{InvokableTool: baseTool}, nil
}

// NewAssignTeamTool 创建 assign_team 工具：为项目安排团队成员。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - tool.BaseTool: 团队安排工具
//   - error: 创建失败的错误
func NewAssignTeamTool(ctx context.Context) (tool.BaseTool, error) {
	return utils.InferTool("assign_team", "Assign team members to a project",
		func(ctx context.Context, req *AssignTeamRequest) (*AssignTeamResponse, error) {
			return &AssignTeamResponse{
				AssignmentID: fmt.Sprintf("TEAM-%d", consistentHashing(req.ProjectName+"team", 1000, 9999)),
				ProjectName:  req.ProjectName,
				TeamMembers:  req.TeamMembers,
				StartDate:    req.StartDate,
				Status:       "confirmed",
			}, nil
		})
}

// GetResearchTools 汇总返回研究子代理使用的工具（search_info）。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - []tool.BaseTool: 研究工具集合
//   - error: 创建失败的错误
func GetResearchTools(ctx context.Context) ([]tool.BaseTool, error) {
	searchTool, err := NewSearchTool(ctx)
	if err != nil {
		return nil, err
	}
	return []tool.BaseTool{searchTool}, nil
}

// GetProjectExecutionTools 汇总返回项目执行子代理使用的工具：
// 需求分析、设计、预算、团队。
//
// 参数：
//   - ctx: 上下文
//
// 返回值：
//   - []tool.BaseTool: 项目执行工具集合
//   - error: 任意工具创建失败的错误
func GetProjectExecutionTools(ctx context.Context) ([]tool.BaseTool, error) {
	analyzeTool, err := NewAnalyzeRequirementsTool(ctx)
	if err != nil {
		return nil, err
	}

	designTool, err := NewCreateDesignTool(ctx)
	if err != nil {
		return nil, err
	}

	budgetTool, err := NewAllocateBudgetTool(ctx)
	if err != nil {
		return nil, err
	}

	teamTool, err := NewAssignTeamTool(ctx)
	if err != nil {
		return nil, err
	}

	return []tool.BaseTool{analyzeTool, designTool, budgetTool, teamTool}, nil
}

// consistentHashing 对字符串取 FNV-1a 哈希，映射到区间 [min, max] 的整数，
// 保证相同输入始终得到相同输出（确定性"随机"）。
func consistentHashing(s string, min, max int) int {
	h := fnv.New32a()
	h.Write([]byte(s))
	hash := h.Sum32()
	return min + int(hash)%(max-min+1)
}
