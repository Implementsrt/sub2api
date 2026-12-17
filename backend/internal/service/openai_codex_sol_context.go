package service

import (
	"encoding/json"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// Some relays charge a higher rate above this input length.
const codexSolContextLimit int64 = 272_000

func isCodexSolContextLimited(model string) bool {
	return openai.IsGPT61SolModelSpelling(model) || openai.GPT62ModelID(model) == "gpt-6.2-sol"
}

func limitCodexSolContextWindows(window, maximum int64) (int64, int64) {
	if maximum <= 0 || maximum > codexSolContextLimit {
		maximum = codexSolContextLimit
	}
	if window <= 0 || window > maximum {
		window = maximum
	}
	return window, maximum
}

func limitCodexSolManifestContext(body []byte, account *Account) ([]byte, error) {
	envelope, models, err := modelCatalogEntries(body, "models")
	if err != nil {
		return nil, err
	}
	changed := false
	for i, raw := range models {
		var model map[string]json.RawMessage
		if json.Unmarshal(raw, &model) != nil {
			continue
		}
		var slug string
		if json.Unmarshal(model["slug"], &slug) != nil {
			continue
		}
		target := slug
		if account != nil && !account.IsOpenAIPassthroughEnabled() {
			target = account.GetMappedModel(slug)
		}
		if !isCodexSolContextLimited(slug) && !isCodexSolContextLimited(target) {
			continue
		}
		var window, maximum, compact int64
		_ = json.Unmarshal(model["context_window"], &window)
		_ = json.Unmarshal(model["max_context_window"], &maximum)
		_ = json.Unmarshal(model["auto_compact_token_limit"], &compact)
		limitedWindow, limitedMax := limitCodexSolContextWindows(window, maximum)
		if window == limitedWindow && maximum == limitedMax && compact <= limitedWindow {
			continue
		}
		model["context_window"] = strconv.AppendInt(nil, limitedWindow, 10)
		model["max_context_window"] = strconv.AppendInt(nil, limitedMax, 10)
		if compact > limitedWindow {
			model["auto_compact_token_limit"] = strconv.AppendInt(nil, limitedWindow, 10)
		}
		models[i], err = json.Marshal(model)
		if err != nil {
			return nil, err
		}
		changed = true
	}
	if !changed {
		return body, nil
	}
	envelope["models"], err = json.Marshal(models)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope)
}
