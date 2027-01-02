package placement

import "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"

type Inputs = tool.Inputs
type Parameter = tool.Parameter

func ParseInputs(data []byte) (Inputs, error) {
	return tool.ParseInputs(data)
}
