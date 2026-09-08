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
// 本文件定义"动态工具搜索"示例使用的两组模拟工具及其输入/输出结构：
// 1. createWeatherTools：天气类动态工具
//    - get_weather：获取指定地点的当前天气；
//    - get_forecast：获取未来多天的天气预报。
// 2. createFinanceTools：金融类动态工具
//    - get_stock_price：获取指定股票代码的当前价格与市场数据；
//    - convert_currency：按当前汇率进行货币换算。
//
// 所有工具都通过 utils.InferTool 基于函数签名自动推断输入输出结构（JSON Schema），
// 并返回模拟数据（不访问真实外部服务）。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/tool: 工具接口
// - github.com/cloudwego/eino/components/tool/utils: 工具推断辅助
package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

// GetWeatherInput 定义 get_weather 工具的输入参数结构。
type GetWeatherInput struct {
	Location string `json:"location" jsonschema:"description=The city and state, e.g. San Francisco, CA"`                 // 地点（城市和州），如 San Francisco, CA
	Unit     string `json:"unit,omitempty" jsonschema:"enum=celsius,enum=fahrenheit,description=The unit of temperature"` // 温度单位（celsius / fahrenheit）
}

// GetWeatherOutput 定义 get_weather 工具的输出结构。
type GetWeatherOutput struct {
	Temperature float64 `json:"temperature"` // 温度
	Unit        string  `json:"unit"`        // 温度单位
	Condition   string  `json:"condition"`   // 天气状况
}

// GetForecastInput 定义 get_forecast 工具的输入参数结构。
type GetForecastInput struct {
	Location string `json:"location" jsonschema:"description=The city and state"`            // 地点（城市和州）
	Days     int    `json:"days" jsonschema:"description=Number of days to forecast (1-10)"` // 预报天数（1-10）
}

// GetForecastOutput 定义 get_forecast 工具的输出结构。
type GetForecastOutput struct {
	Forecasts []DayForecast `json:"forecasts"` // 逐日预报列表
}

// DayForecast 定义单日天气预报数据。
type DayForecast struct {
	Day         string  `json:"day"`         // 日期/天数
	Temperature float64 `json:"temperature"` // 当日温度
	Condition   string  `json:"condition"`   // 当日天气状况
}

// GetStockPriceInput 定义 get_stock_price 工具的输入参数结构。
type GetStockPriceInput struct {
	Ticker         string `json:"ticker" jsonschema:"description=Stock ticker symbol (e.g., AAPL, GOOGL)"`    // 股票代码（如 AAPL、GOOGL）
	IncludeHistory bool   `json:"include_history,omitempty" jsonschema:"description=Include historical data"` // 是否包含历史数据
}

// GetStockPriceOutput 定义 get_stock_price 工具的输出结构。
type GetStockPriceOutput struct {
	Ticker string  `json:"ticker"` // 股票代码
	Price  float64 `json:"price"`  // 当前价格
	Change float64 `json:"change"` // 涨跌幅度
}

// ConvertCurrencyInput 定义 convert_currency 工具的输入参数结构。
type ConvertCurrencyInput struct {
	Amount       float64 `json:"amount" jsonschema:"description=Amount to convert"`                       // 待换算金额
	FromCurrency string  `json:"from_currency" jsonschema:"description=Source currency code (e.g., USD)"` // 源币种代码（如 USD）
	ToCurrency   string  `json:"to_currency" jsonschema:"description=Target currency code (e.g., EUR)"`   // 目标币种代码（如 EUR）
}

// ConvertCurrencyOutput 定义 convert_currency 工具的输出结构。
type ConvertCurrencyOutput struct {
	OriginalAmount  float64 `json:"original_amount"`  // 原金额
	ConvertedAmount float64 `json:"converted_amount"` // 换算后金额
	ExchangeRate    float64 `json:"exchange_rate"`    // 使用的汇率
}

// createWeatherTools 创建并返回天气类的两个动态工具（get_weather、get_forecast）。
// 内部使用固定的模拟数据，不调用真实天气服务。
//
// 返回值：
//   - []tool.BaseTool: 天气工具列表
func createWeatherTools() []tool.BaseTool {
	// get_weather：返回模拟当前天气（固定 22.5°、晴）
	getWeather, _ := utils.InferTool(
		"get_weather",
		"Get the current weather in a given location",
		func(ctx context.Context, input *GetWeatherInput) (*GetWeatherOutput, error) {
			return &GetWeatherOutput{
				Temperature: 22.5,
				Unit:        input.Unit,
				Condition:   "Sunny",
			}, nil
		},
	)

	// get_forecast：按天数生成逐日模拟预报（温度逐日递增 1°、多云）
	getForecast, _ := utils.InferTool(
		"get_forecast",
		"Get the weather forecast for multiple days ahead",
		func(ctx context.Context, input *GetForecastInput) (*GetForecastOutput, error) {
			forecasts := make([]DayForecast, input.Days)
			for i := 0; i < input.Days; i++ {
				forecasts[i] = DayForecast{
					Day:         fmt.Sprintf("Day %d", i+1),
					Temperature: 20.0 + float64(i),
					Condition:   "Partly Cloudy",
				}
			}
			return &GetForecastOutput{Forecasts: forecasts}, nil
		},
	)

	return []tool.BaseTool{getWeather, getForecast}
}

// createFinanceTools 创建并返回金融类的两个动态工具（get_stock_price、convert_currency）。
// 内部使用固定的模拟数据，不访问真实行情服务。
//
// 返回值：
//   - []tool.BaseTool: 金融工具列表
func createFinanceTools() []tool.BaseTool {
	// get_stock_price：返回固定模拟股价（150.25，涨 2.5）
	getStockPrice, _ := utils.InferTool(
		"get_stock_price",
		"Get the current stock price and market data for a given ticker symbol",
		func(ctx context.Context, input *GetStockPriceInput) (*GetStockPriceOutput, error) {
			return &GetStockPriceOutput{
				Ticker: input.Ticker,
				Price:  150.25,
				Change: 2.5,
			}, nil
		},
	)

	// convert_currency：按固定汇率 0.85 进行货币换算
	convertCurrency, _ := utils.InferTool(
		"convert_currency",
		"Convert an amount from one currency to another using current exchange rates",
		func(ctx context.Context, input *ConvertCurrencyInput) (*ConvertCurrencyOutput, error) {
			rate := 0.85
			return &ConvertCurrencyOutput{
				OriginalAmount:  input.Amount,
				ConvertedAmount: input.Amount * rate,
				ExchangeRate:    rate,
			}, nil
		},
	)

	return []tool.BaseTool{getStockPrice, convertCurrency}
}
