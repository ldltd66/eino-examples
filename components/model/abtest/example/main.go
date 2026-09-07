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

// 本示例演示了如何使用 ABRouterChatModel 进行模型 A/B 测试。
// 通过配置不同的模型（OpenAI 和 Ollama），根据路由策略在运行时动态选择模型进行调用。
//
// 示例逻辑：
//   - 如果消息列表为空，选择 OpenAI 模型
//   - 如果最后一条消息是用户消息且内容长度为偶数，选择 OpenAI 模型
//   - 其他情况选择 Ollama 模型
//
// 运行前提：
//   - 设置环境变量：OPENAI_API_KEY, OPENAI_BASE_URL, OPENAI_MODEL
//   - 设置环境变量：OLLAMA_BASE_URL, OLLAMA_MODEL_NAME
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ollama"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	cbutils "github.com/cloudwego/eino/utils/callbacks"

	"github.com/cloudwego/eino-examples/components/model/abtest"
)

func main() {
	ctx := context.Background()

	// 创建回调处理器，用于记录 A/B 测试的模型选择信息
	// 当 ChatModel 的 OnStart 回调触发时，输出选择了哪个模型
	handler := cbutils.NewHandlerHelper().ChatModel(&cbutils.ModelCallbackHandler{
		OnStart: func(ctx context.Context, info *callbacks.RunInfo, input *model.CallbackInput) context.Context {
			if info.Component == components.ComponentOfChatModel {
				log.Printf("[abtest choice] %s", info.Name) // 输出选中的模型名称
			}
			return ctx
		},
	}).Handler()
	// 初始化回调上下文，绑定回调处理器
	ctx = callbacks.InitCallbacks(ctx, &callbacks.RunInfo{Name: "AB-Example", Component: components.ComponentOfChatModel}, handler)

	// 创建 OpenAI 模型实例
	// Temperature 设为 0，使输出更加确定性
	var t float32 = 0
	oai, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:      os.Getenv("OPENAI_API_KEY"),
		BaseURL:     os.Getenv("OPENAI_BASE_URL"),
		Model:       os.Getenv("OPENAI_MODEL"),
		ByAzure:     os.Getenv("OPENAI_BY_AZURE") == "true",
		Temperature: &t,
	})
	if err != nil {
		log.Fatal(err)
	}

	// 创建 Ollama 模型实例（本地模型）
	olm, err := ollama.NewChatModel(ctx, &ollama.ChatModelConfig{
		BaseURL: os.Getenv("OLLAMA_BASE_URL"),
		Model:   os.Getenv("OLLAMA_MODEL_NAME"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// 创建 A/B 测试路由器
	// 路由策略：
	//   - 空消息列表 -> 选择 OpenAI
	//   - 最后一条消息是用户消息且内容长度为偶数 -> 选择 OpenAI
	//   - 其他情况 -> 选择 Ollama
	router := abtest.NewABRouterChatModel(func(ctx context.Context, in []*schema.Message, _ ...model.Option) (string, model.BaseChatModel, error) {
		if len(in) == 0 {
			return "openai", oai, nil
		}
		m := in[len(in)-1]
		if m.Role == schema.User && len(m.Content)%2 == 0 {
			return "openai", oai, nil
		}
		return "ollama", olm, nil
	})

	// 构造输入消息并使用流式调用
	msgs := []*schema.Message{
		schema.SystemMessage("You are a helpful assistant."),
		schema.UserMessage("Tell me a joke about gophers."),
	}

	// 调用路由器的 Stream 方法进行流式调用
	sr, err := router.Stream(ctx, msgs)
	if err != nil {
		log.Fatal(err)
	}
	defer sr.Close()

	// 逐块读取流式响应并输出
	for {
		msg, err := sr.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break // 流读取结束
			}
			log.Fatal(err)
		}
		fmt.Print(msg.Content) // 实时输出模型生成的内容
	}
}
