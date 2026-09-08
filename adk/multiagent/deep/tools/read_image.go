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
// 本文件实现 image_reader 工具：读取本地图片并用视觉模型生成描述。
// - NewToolImageReader：构造函数，接收一个支持多模态的 ChatModel；
// - InvokableRun：打开图片 → base64 编码 → 构造多模态消息（System + User + Image） →
//   调用视觉模型 Generate → 返回文本描述。
//
// 依赖关系：
// - github.com/cloudwego/eino/components/model: BaseChatModel 视觉模型接口
// - github.com/cloudwego/eino/components/tool、schema: 工具接口与 ToolInfo
// - github.com/json-iterator/go: JSON 解析
package tools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	jsoniter "github.com/json-iterator/go"
)

// toolImageReaderInfo 定义 image_reader 工具的 schema 信息
var toolImageReaderInfo = &schema.ToolInfo{
	Name: "image_reader",
	Desc: "Tool for describing image content",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"query": {
			Type:     "string",
			Desc:     "Questions posed about the image",
			Required: true,
		},
		"image_path": {
			Type:     "string",
			Desc:     "The path of the image file",
			Required: true,
		},
	}),
}

// NewToolImageReader 构造图片描述工具，接收支持多模态的视觉模型
func NewToolImageReader(visionModel model.BaseChatModel) tool.InvokableTool {
	return &localToolImageReader{visionModel: visionModel}
}

// localToolImageReader 实现 tool.InvokableTool 接口
type localToolImageReader struct {
	visionModel model.BaseChatModel
}

// Info 返回 image_reader 工具的 schema 信息
func (t *localToolImageReader) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return toolImageReaderInfo, nil
}

// InvokableRun 读取图片并调用视觉模型生成描述
func (t *localToolImageReader) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	var params struct {
		Query     string `json:"query"`
		ImagePath string `json:"image_path"`
	}
	if err := jsoniter.Unmarshal([]byte(argumentsInJSON), &params); err != nil {
		return "", err
	}
	if params.Query == "" || params.ImagePath == "" {
		return "", errors.New("missing parameters")
	}

	// 读取图片文件
	f, err := os.Open(params.ImagePath)
	if err != nil {
		return fmt.Sprintf("open file error: %v, file path: %v", err, params.ImagePath), nil
	}
	defer f.Close()
	fc, err := io.ReadAll(f)
	if err != nil {
		return fmt.Sprintf("read file error: %v, file path: %v", err, params.ImagePath), nil
	}

	// 构造 base64 data URL
	mimeType := http.DetectContentType(fc)
	b64 := base64.StdEncoding.EncodeToString(fc)
	url := fmt.Sprintf("data:%s;base64,%s", mimeType, b64)

	// 构造多模态消息：系统提示 + 用户问题 + 图片
	msgs := []*schema.Message{
		schema.SystemMessage(""), // TODO: 可补充系统提示词
		schema.UserMessage(params.Query),
		{
			Role: schema.User,
			UserInputMultiContent: []schema.MessageInputPart{
				{
					Type: schema.ChatMessagePartTypeImageURL,
					Image: &schema.MessageInputImage{
						MessagePartCommon: schema.MessagePartCommon{
							URL:      &url,
							MIMEType: mimeType,
						},
						Detail: "",
					},
				},
			},
		},
	}

	// 调用视觉模型生成图片描述
	resp, err := t.visionModel.Generate(ctx, msgs)
	if err != nil {
		return "", err
	}

	if resp.Content == "" {
		return "", errors.New("response is empty")
	}

	return resp.Content, nil
}
