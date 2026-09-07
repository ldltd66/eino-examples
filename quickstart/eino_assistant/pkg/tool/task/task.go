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

// 本包实现"任务管理"工具，作为 Agent 可调用的一个 BaseTool。
// 支持五种动作：add（新增）、get（查询详情）、update（更新）、delete（删除）、list（列表）。
// 任务数据通过 Storage 落盘到本地 JSONL 文件。
package task

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/google/uuid"
)

// Action 表示任务操作动作类型。
type Action string

const (
	ActionAdd    Action = "add"
	ActionGet    Action = "get"
	ActionUpdate Action = "update"
	ActionDelete Action = "delete"
	ActionList   Action = "list"
)

// Task 表示一条待办任务。
type Task struct {
	ID        string `json:"id" jsonschema_description:"id of the task"`
	Title     string `json:"title" jsonschema_description:"title of the task"`
	Content   string `json:"content" jsonschema_description:"content of the task"`
	Completed bool   `json:"completed" jsonschema_description:"completed status of the task"`
	Deadline  string `json:"deadline" jsonschema_description:"deadline of the task"`
	IsDeleted bool   `json:"is_deleted" jsonschema:"-"`

	CreatedAt string `json:"created_at" jsonschema_description:"created time of the task"`
}

// TaskRequest 是工具请求结构，包含要执行的动作及相应参数。
type TaskRequest struct {
	Action Action      `json:"action" jsonschema_description:"action to perform, enum:add,update,delete,list"`
	Task   *Task       `json:"task" jsonschema_description:"task to add, update, or delete"`
	List   *ListParams `json:"list" jsonschema_description:"list parameters"`
}

// ListParams 定义列表查询的过滤与分页参数。
type ListParams struct {
	Query  string `json:"query" jsonschema_description:"query to search"`
	IsDone *bool  `json:"is_done" jsonschema_description:"filter by completed status"`
	Limit  *int   `json:"limit" jsonschema_description:"limit the number of results"`
}

// TaskResponse 是工具响应结构。
type TaskResponse struct {
	Status string `json:"status" jsonschema_description:"status of the response"`

	TaskList []*Task `json:"task_list" jsonschema_description:"list of tasks"`

	Error string `json:"error" jsonschema_description:"error message"`
}

// TaskToolImpl 是任务管理工具的实现体，持有配置（含存储）。
type TaskToolImpl struct {
	config *TaskToolConfig
}

// TaskToolConfig 配置任务管理工具；Storage 提供任务数据的持久化能力。
type TaskToolConfig struct {
	Storage *Storage
}

// defaultTaskToolConfig 返回默认配置，存储为默认本地文件存储。
func defaultTaskToolConfig(ctx context.Context) (*TaskToolConfig, error) {
	config := &TaskToolConfig{
		Storage: GetDefaultStorage(),
	}
	return config, nil
}

// NewTaskToolImpl 创建 TaskToolImpl 实例（未立即包装为 BaseTool），config 为空时使用默认值。
func NewTaskToolImpl(ctx context.Context, config *TaskToolConfig) (*TaskToolImpl, error) {
	var err error
	if config == nil {
		config, err = defaultTaskToolConfig(ctx)
		if err != nil {
			return nil, err
		}
	}

	if config.Storage == nil {
		return nil, fmt.Errorf("storage cannot be empty")
	}

	t := &TaskToolImpl{config: config}

	return t, nil
}

// NewTaskTool 创建任务管理 BaseTool，config 为空时使用默认配置。
func NewTaskTool(ctx context.Context, config *TaskToolConfig) (tn tool.BaseTool, err error) {
	if config == nil {
		config, err = defaultTaskToolConfig(ctx)
		if err != nil {
			return nil, err
		}
	}

	if config.Storage == nil {
		return nil, fmt.Errorf("storage cannot be empty")
	}

	t := &TaskToolImpl{config: config}
	tn, err = t.ToEinoTool()
	if err != nil {
		return nil, err
	}
	return tn, nil
}

// ToEinoTool 通过结构推断（InferTool）把 Invoke 方法包装为标准的 BaseTool。
func (t *TaskToolImpl) ToEinoTool() (tool.BaseTool, error) {
	return utils.InferTool("task_manager", "task manager tool, you can add, get, update, delete, list tasks", t.Invoke)
}

// Invoke 根据请求的动作分派到存储层并返回处理结果。
func (t *TaskToolImpl) Invoke(ctx context.Context, req *TaskRequest) (res *TaskResponse, err error) {
	res = &TaskResponse{}

	switch req.Action {
	case ActionAdd:
		if req.Task == nil {
			res.Status = "error"
			res.Error = "task is required for add action"
			return res, nil
		}
		if req.Task.Title == "" {
			res.Status = "error"
			res.Error = "title is required"
			return res, nil
		}
		req.Task.ID = uuid.New().String()
		if err := t.config.Storage.Add(req.Task); err != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("failed to add task: %v", err)
			return res, nil
		}
		res.TaskList = []*Task{req.Task}

	case ActionUpdate:
		if req.Task == nil {
			res.Status = "error"
			res.Error = "task is required for update action"
			return res, nil
		}
		if req.Task.ID == "" {
			res.Status = "error"
			res.Error = "id is required"
			return res, nil
		}
		if err := t.config.Storage.Update(req.Task); err != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("failed to update task: %v", err)
			return res, nil
		}
		res.TaskList = []*Task{req.Task}

	case ActionDelete:
		if req.Task == nil || req.Task.ID == "" {
			res.Status = "error"
			res.Error = "task id is required for delete action"
			return res, nil
		}
		if err := t.config.Storage.Delete(req.Task.ID); err != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("failed to delete task: %v", err)
			return res, nil
		}

	case ActionList:
		if req.List == nil {
			req.List = &ListParams{}
		}
		tasks, err := t.config.Storage.List(req.List)
		if err != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("failed to list tasks: %v", err)
			return res, nil
		}
		res.TaskList = tasks

	default:
		res.Status = "error"
		res.Error = fmt.Sprintf("unknown action: %s", req.Action)
	}

	res.Status = "success"
	return res, nil
}
