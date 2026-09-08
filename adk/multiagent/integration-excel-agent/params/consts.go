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
// 本文件定义 Excel 代理使用的 context 参数键常量：
// - FilePathSessionKey：输入文件所在目录路径；
// - UserAllPreviewFilesSessionKey：工作目录中所有文件预览信息（JSON 字符串）；
// - WorkDirSessionKey：本次任务的工作目录；
// - TaskIDKey：任务唯一标识（UUID）。
package params

const (
	// FilePathSessionKey 存储输入文件目录路径
	FilePathSessionKey = "file_path_session_key"
	// UserAllPreviewFilesSessionKey 存储所有文件的预览信息（JSON）
	UserAllPreviewFilesSessionKey = "user_all_preview_files_session_key"
	// WorkDirSessionKey 存储本次任务的工作目录
	WorkDirSessionKey = "work_dir_session_key"
	// TaskIDKey 存储任务唯一标识
	TaskIDKey = "task_id"
)
