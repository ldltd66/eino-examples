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

// Package model 定义 Deer-Go 应用的领域模型：
// 多 Agent 图的全局状态（State）、Checkpoint 存储（DeerCheckPoint），
// 以及 HTTP 服务层的请求/响应结构（server_model.go）。
package model

import (
	"context"
	"encoding/json"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

func init() {
	// 注册 State 类型，使其支持在 compose 图中参与序列化（Checkpoint、图导出等）
	err := compose.RegisterSerializableType[State]("DeerState")
	if err != nil {
		panic(err)
	}
}

// State 是多 Agent 图的全局状态，跨越所有节点与迭代持久存在。
// 字段说明：
//   - Messages: 用户输入的信息（历史对话消息）
//   - 子图共享变量：
//   - Goto: 控制流程走向的目标节点名（见 biz/consts 的 Agent Name 常量）
//   - CurrentPlan: 当前任务计划
//   - Locale: 语言地区
//   - PlanIterations: 已执行的计划迭代次数
//   - BackgroundInvestigationResults: 背景调查结果（供研究员复用）
//   - InterruptFeedback: 人机交互中断时用户的反馈（如修改计划）
//   - 全局配置变量：
//   - MaxPlanIterations: 计划最大迭代轮数
//   - MaxStepNum: 图最大执行步数
//   - AutoAcceptedPlan: 是否自动接受计划（跳过人工确认）
//   - EnableBackgroundInvestigation: 是否开启背景调查
type State struct {
	// 用户输入的信息
	Messages []*schema.Message `json:"messages,omitempty"`

	// 子图共享变量
	Goto                           string `json:"goto,omitempty"`
	CurrentPlan                    *Plan  `json:"current_plan,omitempty"`
	Locale                         string `json:"locale,omitempty"`
	PlanIterations                 int    `json:"plan_iterations,omitempty"`
	BackgroundInvestigationResults string `json:"background_investigation_results"`
	InterruptFeedback              string `json:"interrupt_feedback,omitempty"`

	// 全局配置变量
	MaxPlanIterations             int  `json:"max_plan_iterations,omitempty"`
	MaxStepNum                    int  `json:"max_step_num,omitempty"`
	AutoAcceptedPlan              bool `json:"auto_accepted_plan"`
	EnableBackgroundInvestigation bool `json:"enable_background_investigation"`
}

// MarshalJSON 自定义 State 的 JSON 序列化。
// 返回值: State 的 JSON 字节数据；序列化失败时返回错误。
func (s *State) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(*s)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// UnmarshalJSON 自定义 State 的 JSON 反序列化（通过 Alias 规避递归调用）。
// 参数:
//   - b: JSON 字节数据
//
// 返回值: error 解析失败时返回错误
func (s *State) UnmarshalJSON(b []byte) error {
	type Alias State
	var tmp Alias
	if err := json.Unmarshal(b, &tmp); err != nil {
		return err
	}
	*s = State(tmp)
	return nil
}

// DeerCheckPoint DeerGo的全局状态存储点，
// 实现CheckPointStore接口，用checkPointID进行索引
// 此处粗略使用map实现，工程上可以用工业存储组件实现
// DeerCheckPoint 实现了 compose.CheckPointStore 接口，用内存 map 按 checkPointID 保存
// 图的检查点数据（即序列化后的全局状态），用于人机交互中断后的现场恢复。
type DeerCheckPoint struct {
	buf map[string][]byte // checkPointID => 序列化后的全局状态
}

// Get 读取指定 checkPointID 的检查点数据。
// 返回值: 数据、是否存在、错误
func (dc *DeerCheckPoint) Get(ctx context.Context, checkPointID string) ([]byte, bool, error) {
	data, ok := dc.buf[checkPointID]
	return data, ok, nil
}

// Set 写入指定 checkPointID 的检查点数据。
func (dc *DeerCheckPoint) Set(ctx context.Context, checkPointID string, checkPoint []byte) error {
	dc.buf[checkPointID] = checkPoint
	return nil
}

// 创建一个全局状态存储点实例并返回
// deerCheckPoint 是包内共享的 Checkpoint 存储单例。
var deerCheckPoint = DeerCheckPoint{
	buf: make(map[string][]byte),
}

// NewDeerCheckPoint 返回 Deer-Go 全局唯一的 Checkpoint 存储实例。
// 参数:
//   - ctx: 上下文
//
// 返回值: 实现 compose.CheckPointStore 接口的存储
func NewDeerCheckPoint(ctx context.Context) compose.CheckPointStore {
	return &deerCheckPoint
}
