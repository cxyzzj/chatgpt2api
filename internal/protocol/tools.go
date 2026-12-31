package protocol

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
	"unicode/utf8"
)

type ToolCall struct {
	Name      string
	Arguments map[string]any
}
type toolXMLCall struct {
	ToolName   string            `xml:"tool_name"`
	Name       string            `xml:"name"`
	Function   string            `xml:"function"`
	Parameters toolXMLParameters `xml:"parameters"`
	Input      toolXMLParameters `xml:"input"`
	Arguments  toolXMLParameters `xml:"arguments"`
}
type toolXMLParameters struct {
	Text   string             `xml:",chardata"`
	Values []toolXMLParameter `xml:",any"`
}
type toolXMLParameter struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
}

// TextInput retains the original tool definitions locally so only the generated
// tool prompt can be shortened after a length error. Never parse user text as tools.
type TextInput struct {
	Messages      []map[string]any
	tools, choice any
}

func PrepareText(messages []map[string]any, tools, choice any) TextInput {
	prompt := toolPrompt(tools, choice, false)
	if prompt == "" {
		return TextInput{Messages: messages}
	}
	return TextInput{
		Messages: append([]map[string]any{{"role": "system", "content": prompt}}, messages...),
		tools:    tools, choice: choice,
	}
}

func (in TextInput) CompactTools() ([]map[string]any, bool) {
	if in.tools == nil || len(in.Messages) == 0 {
		return nil, false
	}
	original, _ := in.Messages[0]["content"].(string)
	short := toolPrompt(in.tools, in.choice, true)
	if short == "" || len(short) >= len(original) {
		return nil, false
	}
	return append([]map[string]any{{"role": "system", "content": short}}, in.Messages[1:]...), true
}

// Limit prose, not the schema. In particular, properties named "description"
// and enum values are data, not documentation.
func compactSchema(schema any) any {
	obj, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		switch k {
		case "description", "examples", "$comment":
			continue
		case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
			if fields, ok := v.(map[string]any); ok {
				next := make(map[string]any, len(fields))
				for name, field := range fields {
					next[name] = compactSchema(field)
				}
				v = next
			}
		case "items", "contains", "additionalProperties", "not", "if", "then", "else", "propertyNames", "unevaluatedProperties":
			v = compactSchema(v)
		case "anyOf", "oneOf", "allOf", "prefixItems":
			if list, ok := v.([]any); ok {
				next := make([]any, len(list))
				for i, item := range list {
					next[i] = compactSchema(item)
				}
				v = next
			}
		}
		out[k] = v
	}
	return out
}

func toolPrompt(tools any, choice any, compact bool) string {
	items, ok := tools.([]any)
	if !ok || len(items) == 0 {
		return ""
	}
	blocks := strings.Builder{}
	for _, raw := range items {
		tool, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		function, _ := tool["function"].(map[string]any)
		name := fmt.Sprint(function["name"])
		if name == "<nil>" {
			name = fmt.Sprint(tool["name"])
		}
		if name == "" || name == "<nil>" {
			continue
		}
		schema := function["parameters"]
		if schema == nil {
			schema = tool["parameters"]
		}
		if schema == nil {
			schema = tool["input_schema"]
		}
		description := function["description"]
		if description == nil {
			description = tool["description"]
		}
		desc, _ := description.(string)
		if compact {
			schema = compactSchema(schema)
			if utf8.RuneCountInString(desc) > 120 {
				desc = string([]rune(desc)[:120]) + "…"
			}
		}
		blocks.WriteString("Tool: " + name + "\n")
		if desc != "" {
			blocks.WriteString("Description: " + desc + "\n")
		}
		blocks.WriteString("Parameters: ")
		encoder := json.NewEncoder(&blocks)
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(schema)
	}
	if blocks.Len() == 0 {
		return ""
	}
	required := choice == "any" || choice == "tool" || choice == "function" || choice == "required"
	if value, ok := choice.(map[string]any); ok {
		switch value["type"] {
		case "any", "tool", "function", "required":
			required = true
		}
	}
	requirement := "Use a provided tool whenever it matches the request."
	if required {
		requirement = "You must call one or more provided tools."
	}
	prompt := "The client provides these tools:\n" + blocks.String() + requirement + "\nTo call tools, output only: <tool_calls><tool_call><tool_name>NAME</tool_name><parameters><PARAM>VALUE</PARAM></parameters></tool_call></tool_calls>"
	return prompt
}

func ParseToolCalls(text string) []ToolCall {
	decoder := xml.NewDecoder(strings.NewReader(text))
	result := []ToolCall{}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "tool_call" && start.Name.Local != "function_call" && start.Name.Local != "invoke" {
			continue
		}
		raw := toolXMLCall{}
		if decoder.DecodeElement(&raw, &start) != nil {
			continue
		}
		name := raw.ToolName
		if name == "" {
			name = raw.Name
		}
		if name == "" {
			name = raw.Function
		}
		if name == "" {
			continue
		}
		parameters := raw.Parameters
		if parameters.Text == "" && len(parameters.Values) == 0 {
			parameters = raw.Input
		}
		if parameters.Text == "" && len(parameters.Values) == 0 {
			parameters = raw.Arguments
		}
		arguments := map[string]any{}
		if json.Unmarshal([]byte(parameters.Text), &arguments) != nil {
			for _, parameter := range parameters.Values {
				var value any
				if json.Unmarshal([]byte(parameter.Text), &value) != nil {
					value = parameter.Text
				}
				arguments[parameter.XMLName.Local] = value
			}
		}
		result = append(result, ToolCall{Name: name, Arguments: arguments})
	}
	return result
}
func VisibleToolText(text string) string {
	if index := strings.Index(text, "<tool_calls"); index >= 0 {
		return text[:index]
	}
	return text
}
