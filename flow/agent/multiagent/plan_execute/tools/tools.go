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

// Package tools 提供了"乐园一日行程规划"所需的全部工具集合与模拟数据。
//
// 数据来源：
//   - data.go       : 模拟的乐园区域步行图、游乐设施 / 表演 / 餐厅数据
//   - theme_park.go : 各类查询 / 校验 / 排程工具的 Go 函数实现
//   - tools.go      : 通过 utils.InferTool 将 Go 函数转换为 eino 工具，
//     并实现执行失败时"以文本形式返回错误"的安全包装（safeTool）
//
// 提供的工具（供 executor 智能体调用）：
//   - 基础查询：营业时间 / 门票价格 / 区域列表 / 入口位置 / 区域间步行时间
//   - 设施查询：排队时长 / 游乐设施详情 / 表演详情 / 餐厅详情
//   - 排程校验：表演时刻表校验 / 表演排期 / 全天行程校验
package tools

import (
	"context"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
)

// GetTools 创建执行者（executor）需要的全部工具，并返回可注册到工具节点的工具列表。
// 每个工具都由 SafeInferTool 包装，保证执行出错时返回的是错误文本而非 panic。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - []tool.BaseTool: 全部工具列表
//   - error: 任一工具创建失败时返回错误
func GetTools(ctx context.Context) (tools []tool.BaseTool, err error) {
	// 查询乐园整体营业时间的工具
	queryTimeTool, err := SafeInferTool("query_theme_park_opening_hour", "查询乐园 A 的整体营业时间", GetParkHour)
	if err != nil {
		return nil, err
	}

	tools = append(tools, queryTimeTool)

	// 查询门票价格的工具
	queryTicketPriceTool, err := SafeInferTool("query_park_ticket_price", "查询乐园 A 的门票价格", GetParkTicketPrice)
	if err != nil {
		return nil, err
	}

	tools = append(tools, queryTicketPriceTool)

	// 列出乐园所有区域的工具（每个游乐设施归属于一个区域）
	listLocationsTool, err := SafeInferTool("list_locations", "列出乐园 A 中的所有区域，每个游乐设施都归属于一个区域", ListLocations)
	if err != nil {
		return nil, err
	}

	tools = append(tools, listLocationsTool)

	// 查询入口区域的工具
	queryEntranceTool, err := SafeInferTool("query_entrance_location", "查询乐园的哪个区域是入口区域", QueryEntrance)
	if err != nil {
		return nil, err
	}
	tools = append(tools, queryEntranceTool)

	// 查询某区域到相邻区域步行时间的工具
	adjacencyTool, err := SafeInferTool("query_location_adjacency_info", "查询乐园 A 中的一个区域到其他相邻区域的步行时间，以分钟为单位", GetAdjacentLocation)
	if err != nil {
		return nil, err
	}

	tools = append(tools, adjacencyTool)

	// 查询一个或多个游乐设施排队时长的工具
	queueTimeTool, err := SafeInferTool("query_attraction_queue_time", "query the queue time of one or more attractions, in minutes", GetQueueTime)
	if err != nil {
		return nil, err
	}

	tools = append(tools, queueTimeTool)

	// 查询游乐设施详细信息的工具
	queryAttractionTool, err := SafeInferTool("query_attraction_info", "query the detailed information of one or more attractions", GetAttractionInfo)
	if err != nil {
		return nil, err
	}

	tools = append(tools, queryAttractionTool)

	// 查询表演详细信息的工具
	queryPerformanceTool, err := SafeInferTool("query_performance_info", "query the detailed information of one or more performances", GetPerformanceInfo)
	if err != nil {
		return nil, err
	}
	tools = append(tools, queryPerformanceTool)

	// 查询餐厅详细信息的工具
	queryRestaurantTool, err := SafeInferTool("query_restaurant_info", "query the detailed information of one or more restaurants", GetRestaurantInfo)
	if err != nil {
		return nil, err
	}
	tools = append(tools, queryRestaurantTool)

	// 校验表演开始时间是否与演出时刻表吻合的工具
	validatePerformanceTimeTableTool, err := SafeInferTool("validate_performance_time_table", "validate whether the chosen start time of a performance matches the performance's time table", ValidatePerformanceTimeTable)
	if err != nil {
		return nil, err
	}
	tools = append(tools, validatePerformanceTimeTableTool)

	// 将选中的表演安排到一天时间段的工具
	arrangePerformancesTool, err := SafeInferTool("arrange_performances", "arrange the chosen performances into time slots of the day, according to the performances' time tables and duration", ArrangePerformances)
	if err != nil {
		return nil, err
	}
	tools = append(tools, arrangePerformancesTool)

	// 校验一整天的行程项是否有效的工具
	ValidatePlanItemsTool, err := SafeInferTool("validate_plan_items", "validate whether the plan items for a full day's plan is valid", ValidatePlanItems)
	if err != nil {
		return nil, err
	}
	tools = append(tools, ValidatePlanItemsTool)

	return tools, nil
}

// safeTool 包装一个 tool.InvokableTool，将执行错误转换为正常的文本返回。
// 这样模型调用工具失败时得到的是"错误说明文本"而非异常，便于模型根据报错信息自行调整。
type safeTool struct {
	tool.InvokableTool
}

// Info 透传内部工具的工具元信息。
func (s safeTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return s.InvokableTool.Info(ctx)
}

// InvokableRun 执行内部工具；若内部执行出错，则把错误信息以字符串形式返回（error 恒为 nil）。
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: JSON 格式的参数
//   - opts: 工具调用选项
//
// 返回值:
//   - string: 工具执行结果；出错时为错误信息文本
//   - error: 恒为 nil（错误已被吞入结果文本）
func (s safeTool) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	out, e := s.InvokableTool.InvokableRun(ctx, argumentsInJSON, opts...)
	if e != nil {
		return e.Error(), nil
	}

	return out, nil
}

// SafeInferTool 通过 utils.InferTool 把 Go 函数转换为 eino 工具，
// 并套上 safeTool 安全包装（执行错误转为文本返回）。
// 泛型参数:
//   - T: 入参结构体类型（json tag 描述字段）
//   - D: 返回值类型
//
// 参数:
//   - toolName: 工具名称
//   - toolDesc: 工具描述
//   - i: 支持泛型的工具函数
//
// 返回值:
//   - tool.InvokableTool: 安全包装后的可调用工具
//   - error: InferTool 推断参数 schema 失败时返回错误
func SafeInferTool[T, D any](toolName, toolDesc string, i utils.InvokeFunc[T, D]) (tool.InvokableTool, error) {
	t, err := utils.InferTool(toolName, toolDesc, i)
	if err != nil {
		return nil, err
	}

	return safeTool{
		InvokableTool: t,
	}, nil
}
