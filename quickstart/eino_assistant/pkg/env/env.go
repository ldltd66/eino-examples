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

// 本包负责加载 .env 环境变量文件，并提供必需环境变量检查工具。
// 使用 godotenv 加载项目根目录下的 .env 文件，加载失败时直接终止程序（Fatal）。
package env

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

// init 在包初始化阶段加载 .env 文件，失败则终止程序。
func init() {
	err := godotenv.Load()
	if err != nil {
		log.Fatalf("❌ [ERROR] Error loading .env file: %v", err)
	}
}

// MustHasEnvs 校验给定的环境变量是否都已设置，任一缺失则 Fatal 退出。
func MustHasEnvs(envs ...string) {
	for _, env := range envs {
		if os.Getenv(env) == "" {
			log.Fatalf("❌ [ERROR] env [%s] is required, but is not set now, please check your .env file", env)
		}
	}
}
