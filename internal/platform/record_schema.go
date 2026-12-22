package platform

import (
	"encoding/json"
	"fmt"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/pkg/records"
)

// Keep the MCP schema and the model's parameters identical. Named cells
// let providers describe dynamic columns without an empty object schema.
func recordParameters(d recordDef) sdktypes.ParameterSchema {
	type prop = sdktypes.PropertyDef
	text := prop{Type: "string"}
	array := func(required string, properties map[string]prop) prop {
		return prop{Type: "array", Items: &prop{Type: "object", Properties: properties, Required: strings.Fields(required)}}
	}
	cells := array("field", map[string]prop{"field": text, "text": text, "number": {Type: "number"}, "boolean": {Type: "boolean"}})
	cells.Description = "One value per field. Set exactly one of text, number or boolean. Dates use text in YYYY-MM-DD format."
	params := sdktypes.ParameterSchema{Type: "object", Properties: map[string]prop{}, Required: strings.Fields(d.required)}
	for _, key := range strings.Fields(d.required + " " + d.optional) {
		p := text
		switch key {
		case "fields":
			p = array("name type", map[string]prop{"name": text, "type": {Type: "string", Enum: []string{"text", "number", "boolean", "date"}}})
		case "workflows":
			p = array("view action", map[string]prop{"view": text, "action": text})
		case "views":
			p = array("name filter", map[string]prop{"name": text, "filter": cells})
		case "filter", "values":
			p = cells
		case "version":
			p.Type = "integer"
		case "remove":
			p.Type = "boolean"
		case "mode":
			p.Enum = []string{"self", "coordinate"}
		}
		if p.Description == "" {
			p.Description = fieldHelp[key]
		}
		params.Properties[key] = p
	}
	return params
}

type recordArgs struct {
	text              map[string]string
	version           int64
	remove            bool
	fields, workflows map[string]string
	views             map[string]records.Fields
	filter, values    records.Fields
}

func cellsOf(raw any) (records.Fields, error) {
	out := records.Fields{}
	cells, ok := raw.([]any)
	if !ok || len(cells) == 0 {
		return nil, records.ErrInvalid
	}
	for _, v := range cells {
		cell, _ := v.(map[string]any)
		field, _ := cell["field"].(string)
		if field == "" || len(cell) != 2 || out[field] != nil {
			return nil, records.ErrInvalid
		}
		for _, key := range []string{"text", "number", "boolean"} {
			if val, ok := cell[key]; ok {
				out[field] = val
			}
		}
		if out[field] == nil {
			return nil, records.ErrInvalid
		}
	}
	return out, nil
}

func decodeRecordArgs(params sdktypes.ParameterSchema, raw json.RawMessage) (recordArgs, error) {
	a := recordArgs{text: map[string]string{}, fields: map[string]string{}, workflows: map[string]string{}, views: map[string]records.Fields{}}
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return a, records.ErrInvalid
	}
	if err := sdktypes.ValidateToolArgs(params, input); err != nil {
		return a, err
	}
	for k, v := range input {
		if _, ok := params.Properties[k]; !ok || v == nil {
			return a, fmt.Errorf("%w: unexpected field %s", records.ErrInvalid, k)
		}
		switch k {
		case "version":
			num, ok := v.(float64)
			if !ok || num < 0 || num > 1<<53-1 || num != float64(int64(num)) {
				return a, records.ErrInvalid
			}
			a.version = int64(num)
		case "remove":
			a.remove, _ = v.(bool)
		case "values", "filter":
			fields, err := cellsOf(v)
			if err != nil {
				return a, err
			}
			if k == "values" {
				a.values = fields
			} else {
				a.filter = fields
			}
		case "fields", "workflows", "views":
			list, ok := v.([]any)
			if !ok {
				return a, records.ErrInvalid
			}
			for _, val := range list {
				item, _ := val.(map[string]any)
				if len(item) != 2 {
					return a, records.ErrInvalid
				}
				name, _ := item["name"].(string)
				switch k {
				case "fields":
					kind, _ := item["type"].(string)
					if kind == "" || a.fields[name] != "" {
						return a, records.ErrInvalid
					}
					a.fields[name] = kind
				case "workflows":
					view, _ := item["view"].(string)
					action, _ := item["action"].(string)
					if action == "" || a.workflows[view] != "" {
						return a, records.ErrInvalid
					}
					a.workflows[view] = action
				case "views":
					f, err := cellsOf(item["filter"])
					if err != nil || a.views[name] != nil {
						return a, records.ErrInvalid
					}
					a.views[name] = f
				}
			}
		default:
			text, ok := v.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return a, fmt.Errorf("provide %s", k)
			}
			a.text[k] = text
		}
	}
	return a, nil
}
