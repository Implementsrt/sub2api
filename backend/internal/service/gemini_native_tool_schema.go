package service

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// Gemini REST represents int64 limits as strings, but some AI Studio relays
// require numeric values in a function declaration's parameters.
func normalizeGeminiNativeToolArrayLimits(body []byte) []byte {
	rawTools := gjson.GetBytes(body, "tools")
	if !rawTools.IsArray() {
		return body
	}

	var tools []any
	decoder := json.NewDecoder(strings.NewReader(rawTools.Raw))
	decoder.UseNumber()
	if err := decoder.Decode(&tools); err != nil {
		return body
	}

	changed := false
	for _, rawTool := range tools {
		tool, _ := rawTool.(map[string]any)
		for _, key := range []string{"functionDeclarations", "function_declarations"} {
			declarations, _ := tool[key].([]any)
			for _, rawDeclaration := range declarations {
				declaration, _ := rawDeclaration.(map[string]any)
				changed = normalizeGeminiSchemaArrayLimits(declaration["parameters"]) || changed
			}
		}
	}
	if !changed {
		return body
	}

	encodedTools, err := json.Marshal(tools)
	if err != nil {
		return body
	}
	normalized, err := sjson.SetRawBytes(body, "tools", encodedTools)
	if err != nil {
		return body
	}
	return normalized
}

func normalizeGeminiSchemaArrayLimits(value any) bool {
	schema, ok := value.(map[string]any)
	if !ok {
		return false
	}

	changed := false
	for _, key := range []string{"minItems", "maxItems", "min_items", "max_items"} {
		raw, exists := schema[key]
		if !exists {
			continue
		}
		if original, ok := raw.(json.Number); ok {
			if count, err := original.Int64(); err == nil && count >= 0 && original.String() != "-0" {
				continue
			}
		}
		// Parse strings and alternate number formats with protobuf's exact int64 decoder.
		var count wrapperspb.Int64Value
		encoded, err := json.Marshal(raw)
		if err == nil && protojson.Unmarshal(encoded, &count) == nil && count.Value >= 0 {
			schema[key] = json.Number(strconv.FormatInt(count.Value, 10))
		} else {
			delete(schema, key)
		}
		changed = true
	}

	for _, key := range []string{"properties", "defs"} {
		children, _ := schema[key].(map[string]any)
		for _, child := range children {
			changed = normalizeGeminiSchemaArrayLimits(child) || changed
		}
	}
	for _, key := range []string{"items", "additionalProperties", "additional_properties"} {
		changed = normalizeGeminiSchemaArrayLimits(schema[key]) || changed
	}
	for _, key := range []string{"anyOf", "any_of"} {
		children, _ := schema[key].([]any)
		for _, child := range children {
			changed = normalizeGeminiSchemaArrayLimits(child) || changed
		}
	}
	return changed
}
