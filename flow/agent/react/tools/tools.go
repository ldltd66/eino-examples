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

// Package tools 定义了 ReAct 示例中使用的两个工具：查询餐厅和查询菜品。
// 这些工具实现了 tool.InvokableTool 接口，可以被 Eino 框架的 Agent 调用。
// 工具的数据来源是内存中的假数据库（见 service.go）。
package tools

import (
	"context"
	"encoding/json"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// GetRestaurantTool 创建并返回一个查询餐厅的工具实例。
// 返回值: 一个具备查询餐厅能力的 tool.InvokableTool
func GetRestaurantTool() tool.InvokableTool {
	return &ToolQueryRestaurants{
		backService: restService,
	}
}

// GetDishTool 创建并返回一个查询菜品工具实例。
// 返回值: 一个具备查询菜品能力的 tool.InvokableTool
func GetDishTool() tool.InvokableTool {
	return &ToolQueryDishes{
		backService: restService,
	}
}

// ToolQueryRestaurants 实现查询餐厅的工具。
// backService 是对后端假服务的引用，用于实际执行查询。
type ToolQueryRestaurants struct {
	backService *fakeService // fake service. 模拟的后端服务
}

// Info 返回该工具的描述信息（可供大模型理解工具的用途和参数）。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *schema.ToolInfo: 工具元信息，包括名称、描述和参数定义
//   - error: 错误信息
func (t *ToolQueryRestaurants) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "query_restaurants",
		Desc: "Query restaurants",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"location": {
				Type:     "string",
				Desc:     "The location of the restaurant",
				Required: true,
			},
			"topn": {
				Type: "number",
				Desc: "top n restaurant in some location sorted by score",
			},
		}),
	}, nil
}

// InvokableRun 是工具的实际执行逻辑。
// tool 接收的参数和返回都是 string, 就如大模型的 tool call 的返回一样, 因此需要自行处理参数和结果的序列化.
// 返回的 content 会作为 schema.Message 的 content, 一般来说是作为大模型的输入, 因此处理成大模型能更好理解的结构最好.
// 因此，如果是 json 格式，就需要注意 key 和 value 的表意, 不要用 int Enum 代表一个业务含义，比如 `不要用 1 代表 male, 2 代表 female` 这类.
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: 大模型生成的 JSON 格式的工具参数
//   - opts: 工具调用选项
//
// 返回值:
//   - string: JSON 格式的工具执行结果
//   - error: 错误信息
func (t *ToolQueryRestaurants) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	// 解析参数：将 JSON 字符串解析为结构化的查询参数
	p := &QueryRestaurantsParam{}
	err := json.Unmarshal([]byte(argumentsInJSON), p)
	if err != nil {
		return "", err
	}
	// 默认返回排名前 3 的餐厅
	if p.Topn == 0 {
		p.Topn = 3
	}

	// 请求后端服务：根据地点查询餐厅列表
	rests, err := t.backService.QueryRestaurants(ctx, p)
	if err != nil {
		return "", err
	}

	// 序列化结果：将结构化查询结果转换为 JSON 字符串返回
	res, err := json.Marshal(rests)
	if err != nil {
		return "", err
	}

	return string(res), nil
}

// QueryRestaurantsParam 定义查询餐厅的工具参数结构。
// Location 表示餐厅所在位置（必填），Topn 表示返回前多少个结果。
type QueryRestaurantsParam struct {
	Location string `json:"location"`
	Topn     int    `json:"topn"`
}

// Restaurant 定义餐厅的数据结构。
// ID 为餐厅唯一标识，Name 为餐厅名称，Place 为所在城市，
// Desc 为描述信息，Score 为评分。
type Restaurant struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Place string `json:"place"`
	Desc  string `json:"desc"`
	Score int    `json:"score"`
}

// ToolQueryDishes 实现查询菜品的工具。
type ToolQueryDishes struct {
	backService *fakeService // fake service. 模拟的后端服务
}

// Info 返回该工具的描述信息（可供大模型理解工具的用途和参数）。
// 参数:
//   - ctx: 上下文
//
// 返回值:
//   - *schema.ToolInfo: 工具元信息
//   - error: 错误信息
func (t *ToolQueryDishes) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "query_dishes",
		Desc: "查询一家餐厅有哪些菜品",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"restaurant_id": {
				Type:     "string",
				Desc:     "The id of one restaurant",
				Required: true,
			},
			"topn": {
				Type: "number",
				Desc: "top n dishes in one restaurant sorted by score",
			},
		}),
	}, nil
}

// InvokableRun 是查询菜品工具的实际执行逻辑。
// 参数:
//   - ctx: 上下文
//   - argumentsInJSON: 大模型生成的 JSON 格式的工具参数
//   - opts: 工具调用选项
//
// 返回值:
//   - string: JSON 格式的工具执行结果
//   - error: 错误信息
func (t *ToolQueryDishes) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	// 解析参数：将 JSON 字符串解析为结构化的查询参数
	p := &QueryDishesParam{}
	err := json.Unmarshal([]byte(argumentsInJSON), p)
	if err != nil {
		return "", err
	}

	// 默认返回排名前 5 的菜品
	if p.Topn == 0 {
		p.Topn = 5
	}

	// 请求后端服务：根据餐厅 ID 查询菜品列表
	rests, err := t.backService.QueryDishes(ctx, p)
	if err != nil {
		return "", err
	}

	// 序列化结果：将结构化查询结果转换为 JSON 字符串返回
	res, err := json.Marshal(rests)
	if err != nil {
		return "", err
	}

	return string(res), nil
}

// QueryDishesParam 定义查询菜品的工具参数结构。
// RestaurantID 表示餐厅 ID（必填），Topn 表示返回前多少个结果。
type QueryDishesParam struct {
	RestaurantID string `json:"restaurant_id"`
	Topn         int    `json:"topn"`
}

// Dish 定义菜品的数据结构。
// Name 为菜品名称，Desc 为描述，Price 为价格，Score 为评分。
type Dish struct {
	Name  string `json:"name"`
	Desc  string `json:"desc"`
	Price int    `json:"price"`
	Score int    `json:"score"`
}
