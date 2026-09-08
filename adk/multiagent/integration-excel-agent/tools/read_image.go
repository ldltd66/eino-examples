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
// 本文件实现 image_reader 工具，用于描述一张图片的内容。
// 其内部调用视觉多模态模型（visionModel）对图片进行理解并返回描述文本：
// - 读取指定路径的图片文件，转换为 data URL（base64 编码）；
// - 构造包含系统消息、用户问题与图片的多模态消息列表；
// - 调用视觉模型生成对图片的描述。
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

// toolImageReaderInfo 描述 image_reader 工具的名称、用途与参数。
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

// NewToolImageReader 创建 image_reader 工具实例，需要传入视觉模型。
func NewToolImageReader(visionModel model.BaseChatModel) tool.InvokableTool {
	return &localToolImageReader{visionModel: visionModel}
}

// localToolImageReader image_reader 工具的底层实现。
type localToolImageReader struct {
	visionModel model.BaseChatModel
}

// Info 返回 image_reader 工具的描述信息。
func (t *localToolImageReader) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return toolImageReaderInfo, nil
}

// InvokableRun 读取图片并调用视觉模型生成对图片的描述。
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

	f, err := os.Open(params.ImagePath)
	if err != nil {
		return fmt.Sprintf("open file error: %v, file path: %v", err, params.ImagePath), nil
	}
	defer f.Close()
	fc, err := io.ReadAll(f)
	if err != nil {
		return fmt.Sprintf("read file error: %v, file path: %v", err, params.ImagePath), nil
	}

	// 将图片文件编码为 data URL，供多模态消息引用
	mimeType := http.DetectContentType(fc)
	b64 := base64.StdEncoding.EncodeToString(fc)
	url := fmt.Sprintf("data:%s;base64,%s", mimeType, b64)
	msgs := []*schema.Message{
		schema.SystemMessage(""), // TODO: fill system prompt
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

	// 调用视觉多模态模型生成对图片内容的描述
	resp, err := t.visionModel.Generate(ctx, msgs)
	if err != nil {
		return "", err
	}

	if resp.Content == "" {
		return "", errors.New("response is empty")
	}

	return resp.Content, nil
}
