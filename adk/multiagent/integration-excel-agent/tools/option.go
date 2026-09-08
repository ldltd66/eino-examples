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
// 本文件定义工具通用 options 结构体：携带 commandline.Operator，
// 用于在工具选项链中传递操作器实例（如 bash/edit_file/tree 等工具
// 通过 tool.GetImplSpecificOptions 获取它来执行实际的文件/命令操作）。
package tools

import (
	"github.com/cloudwego/eino-ext/components/tool/commandline"
)

// options 工具选项，携带 Operator 用于实际文件/命令操作
type options struct {
	op commandline.Operator
}
