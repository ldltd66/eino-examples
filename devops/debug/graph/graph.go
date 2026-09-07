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

/*
 * 文件功能说明（debug/graph/graph.go）
 *
 * 本文件属于 eino devops 调试示例的 graph 包，包含两个图（Graph）示例：
 *
 *  1. RegisterSimpleGraph —— 简单图示例：
 *     演示图如何嵌套另一个图作为节点（子图）。拓扑结构如下：
 *       START --> node_1 --> node_2(子图 sg) --> node_3 --> END
 *     其中 node_2 是一个被当作节点嵌入的外层图节点，其内部又是子图：
 *       (子图 sg 内部) START --> sg_node_1 --> END
 *     这种“图中有图”的能力是 Eino 组合复用的重要特性，也方便在调试界面中
 *     以层级方式查看拓扑。
 *
 *  2. RegisterAnyInputGraph —— 任意输入类型图示例：
 *     演示图的第一层输入可以是 map[string]any（任意类型值组成的映射），
 *     并在节点中对不同类型（string/int）做分支处理，最后拼接成字符串输出。
 *     该示例重点配套 eino dev 调试插件使用，见 RegisterAnyInputGraph 的注释。
 */

package graph

import (
	"context"
	"fmt"

	// compose 是 Eino 的组合（编排）核心包，提供 Graph/Chain/Workflow 等组件的构建与编译
	"github.com/cloudwego/eino/compose"

	// logs 是内部统一的日志封装
	"github.com/cloudwego/eino-examples/internal/logs"
)

// RegisterSimpleGraph 注册并运行一个简单图（Graph）示例。
//
// 功能：
//  1. 创建外层图 g，其输入输出类型均为 string；
//  2. 外层图包含普通 Lambda 节点 node_1、node_3，以及一个嵌套子图节点 node_2；
//  3. 子图 sg 内部再包含一个 Lambda 节点 sg_node_1；
//  4. 编译并调用，打印最终输出结果。
//
// 参数：
//   - ctx：上下文，用于控制编译和执行过程中的取消、超时与信息传递。
//
// 返回值：
//   - 无。结果通过 logs 日志输出，错误则记录日志后返回。
func RegisterSimpleGraph(ctx context.Context) {
	// 创建外层图 g，输入输出类型均为 string。
	g := compose.NewGraph[string, string]()

	// 在外层图 g 中添加普通 Lambda 节点 node_1：给输入追加 " process by node_1,"。
	_ = g.AddLambdaNode("node_1", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_1,", nil
	}))

	// 创建子图 sg（也是一个输入输出类型均为 string 的图），
	// 稍后会作为 node_2 嵌入到外层图 g 中。
	sg := compose.NewGraph[string, string]()
	// 子图内部添加 Lambda 节点 sg_node_1：给输入追加 " process by sg_node_1,"。
	_ = sg.AddLambdaNode("sg_node_1", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by sg_node_1,", nil
	}))

	// 子图内部连线：START --> sg_node_1
	_ = sg.AddEdge(compose.START, "sg_node_1")

	// 子图内部连线：sg_node_1 --> END
	_ = sg.AddEdge("sg_node_1", compose.END)

	// 将子图 sg 作为外层图 g 的一个节点，节点名为 "node_2"。
	// AddGraphNode 支持把编译前的 Graph/Chain/Workflow 嵌套进另一张图。
	_ = g.AddGraphNode("node_2", sg)

	// 在外层图 g 中添加 Lambda 节点 node_3：给输入追加 " process by node_3,"。
	_ = g.AddLambdaNode("node_3", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_3,", nil
	}))

	// 外层图连线：START --> node_1
	_ = g.AddEdge(compose.START, "node_1")

	// 外层图连线：node_1 --> node_2（node_2 会触发子图 sg 的整体执行）
	_ = g.AddEdge("node_1", "node_2")

	// 外层图连线：node_2 --> node_3
	_ = g.AddEdge("node_2", "node_3")

	// 外层图连线：node_3 --> END
	_ = g.AddEdge("node_3", compose.END)

	// 编译外层图 g（会一并编译其内部的子图 sg）。
	r, err := g.Compile(ctx)
	if err != nil {
		logs.Errorf("compile graph failed, err=%v", err)
		return
	}

	// 调用图：传入初始文本，子图作为 node_2 在中间执行。
	message, err := r.Invoke(ctx, "eino graph test")
	if err != nil {
		logs.Errorf("invoke graph failed, err=%v", err)
		return
	}

	// 打印执行结果。
	// 预期输出："eino simple graph output is: eino graph test process by node_1, process by sg_node_1, process by node_3,"
	logs.Infof("eino simple graph output is: %v", message)
}

// When using eino debugging plugin, in the input box, you need to specify the concrete type of 'any' in map[string]any.
// For example, you can input the following data for debugging:
//
//	{
//		"name": {
//			"_value": "alice",
//			"_eino_go_type": "string"
//		},
//		"score": {
//			"_value": "99",
//			"_eino_go_type": "int"
//		}
//	}
//
// 使用 eino 调试插件（eino dev）时，在调试输入框中，对于 map[string]any 类型的输入，
// 需要显式声明每个 'any' 值的具体 Go 类型，插件才能正确反序列化调试数据。示例如下：
// {
//
//	"name": { "_value": "alice", "_eino_go_type": "string" },  // 字符串类型的值
//	"score": { "_value": "99",   "_eino_go_type": "int"    }   // int 类型的值
//
// }
func RegisterAnyInputGraph(ctx context.Context) {
	// 创建输入类型为 map[string]any、输出类型为 string 的图。
	// 它演示了 Eino 图的入口节点如何接收“任意类型映射”作为输入。
	g := compose.NewGraph[map[string]any, string]()

	// 节点 node_1：接收 map[string]any 输入，按下述规则拼接字符串：
	//   - 值为 string 类型的键，格式化为 "k:v,"
	//   - 值为 int 类型的键，格式化为 "k:v"（不带逗号）
	//   - 其他类型返回错误，提示不支持的类型。
	_ = g.AddLambdaNode("node_1", compose.InvokableLambda(func(ctx context.Context, input map[string]any) (output string, err error) {
		// 遍历 map（Go 遍历是无序的，此处输出顺序不保证稳定）
		for k, v := range input {
			// 通过类型断言（type switch）按具体类型分别处理
			switch v := v.(type) {
			case string:
				output += k + ":" + v + ","
			case int:
				output += k + ":" + fmt.Sprintf("%d", v)
			default:
				// 遇到不支持的类型，返回错误并终止节点执行
				return "", fmt.Errorf("unsupported type: %T", v)
			}
		}

		return output, nil
	}))

	// 节点 node_2：接收 string 输入（即 node_1 的输出），继续追加文本。
	_ = g.AddLambdaNode("node_2", compose.InvokableLambda(func(ctx context.Context, input string) (output string, err error) {
		return input + " process by node_2,", nil
	}))

	// 连线：START --> node_1（此处 node_1 是入口节点，接收 map[string]any 输入）
	_ = g.AddEdge(compose.START, "node_1")

	// 连线：node_1 --> node_2（类型自动从 map[string]any 转为 string）
	_ = g.AddEdge("node_1", "node_2")

	// 连线：node_2 --> END
	_ = g.AddEdge("node_2", compose.END)

	// 编译图。
	r, err := g.Compile(ctx)
	if err != nil {
		logs.Errorf("compile graph failed, err=%v", err)
		return
	}

	// 调用图：以 map[string]any 作为输入，包含 string 与 int 两种类型的值。
	// 预期 node_1 输出形如 "name:bob,score:100"（键遍历顺序不定），
	// 再经 node_2 追加后缀后打印。
	message, err := r.Invoke(ctx, map[string]any{"name": "bob", "score": 100})
	if err != nil {
		logs.Errorf("invoke graph failed, err=%v", err)
		return
	}

	logs.Infof("eino any input graph output is: %v", message)
}
