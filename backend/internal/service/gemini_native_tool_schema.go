package service

import (
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// Gemini REST represents Schema's int64 limits as strings, but some AI Studio
// relays require numeric values. JSON Schema fields use a separate wire format.
func normalizeGeminiNativeSchemaLimits(body []byte, countTokens bool) []byte {
	body = normalizeGeminiRequestSchemaFields(body, "")
	if countTokens {
		for _, key := range []string{"generateContentRequest", "generate_content_request"} {
			body = normalizeGeminiRequestSchemaFields(body, key+".")
		}
	}
	return body
}

func normalizeGeminiRequestSchemaFields(body []byte, prefix string) []byte {
	body = rewriteGeminiSchemaField(body, prefix+"tools", normalizeGeminiToolSchemas)
	for _, key := range []string{"generationConfig", "generation_config"} {
		body = rewriteGeminiSchemaField(body, prefix+key, normalizeGeminiGenerationSchema)
	}
	return body
}

func rewriteGeminiSchemaField(body []byte, path string, normalize func(any) bool) []byte {
	field := gjson.GetBytes(body, path)
	if field.Type != gjson.JSON {
		return body
	}

	var value any
	decoder := json.NewDecoder(strings.NewReader(field.Raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil || !normalize(value) {
		return body
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return body
	}
	normalized, err := sjson.SetRawBytes(body, path, encoded)
	if err != nil {
		return body
	}
	return normalized
}

func normalizeGeminiToolSchemas(value any) bool {
	tools, _ := value.([]any)
	changed := false
	for _, rawTool := range tools {
		tool, _ := rawTool.(map[string]any)
		for _, key := range []string{"functionDeclarations", "function_declarations"} {
			declarations, _ := tool[key].([]any)
			for _, rawDeclaration := range declarations {
				declaration, _ := rawDeclaration.(map[string]any)
				changed = normalizeGeminiSchemaInt64Limits(declaration["parameters"]) || changed
				changed = normalizeGeminiSchemaInt64Limits(declaration["response"]) || changed
			}
		}
	}
	return changed
}

func normalizeGeminiGenerationSchema(value any) bool {
	config, _ := value.(map[string]any)
	changed := normalizeGeminiSchemaInt64Limits(config["responseSchema"])
	return normalizeGeminiSchemaInt64Limits(config["response_schema"]) || changed
}

func normalizeGeminiSchemaInt64Limits(value any) bool {
	schema, ok := value.(map[string]any)
	if !ok {
		return false
	}

	changed := false
	for _, key := range []string{
		"minItems", "maxItems", "min_items", "max_items",
		"minLength", "maxLength", "min_length", "max_length",
		"minProperties", "maxProperties", "min_properties", "max_properties",
	} {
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
			schema[key] = count.Value
		} else {
			delete(schema, key)
		}
		changed = true
	}

	for _, key := range []string{"properties", "defs"} {
		children, _ := schema[key].(map[string]any)
		for _, child := range children {
			changed = normalizeGeminiSchemaInt64Limits(child) || changed
		}
	}
	for _, key := range []string{"items", "additionalProperties", "additional_properties"} {
		changed = normalizeGeminiSchemaInt64Limits(schema[key]) || changed
	}
	for _, key := range []string{"anyOf", "any_of"} {
		children, _ := schema[key].([]any)
		for _, child := range children {
			changed = normalizeGeminiSchemaInt64Limits(child) || changed
		}
	}
	return changed
}
