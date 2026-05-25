package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/openai"
)

const (
	BackendCloud = "cloud"
	BackendLocal = "local"

	LocalModel350MQ8 = "lfm2.5-350m-q8"
	LocalModel12BQ6  = "lfm2.5-1.2b-q6"
)

type LocalModelSpec struct {
	ID          string
	DisplayName string
	Filename    string
}

var localModelRegistry = map[string]LocalModelSpec{
	LocalModel350MQ8: {
		ID:          LocalModel350MQ8,
		DisplayName: "LFM2.5 350M Q8",
		Filename:    "LFM2.5-350M-Q8_0.gguf",
	},
	LocalModel12BQ6: {
		ID:          LocalModel12BQ6,
		DisplayName: "LFM2.5 1.2B Q6_K",
		Filename:    "LFM2.5-1.2B-Instruct-Q6_K.gguf",
	},
}

func normalizeBackend(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case BackendLocal:
		return BackendLocal
	default:
		return BackendCloud
	}
}

func normalizeRequestedModel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return LocalModel12BQ6
	}
	return value
}

func localModelSpec(id string) (LocalModelSpec, error) {
	spec, ok := localModelRegistry[id]
	if !ok {
		return LocalModelSpec{}, fmt.Errorf("unknown local model %q", id)
	}
	return spec, nil
}

func modelForRequest(ctx context.Context, backend string, modelID string) (llms.Model, string, error) {
	switch backend {
	case BackendLocal:
		return newLocalModel(ctx, modelID)
	default:
		if strings.TrimSpace(deepSeekAPIKey) == "" {
			return nil, "", fmt.Errorf("DeepSeek API key is not configured. Build with DEEPSEEK_API_KEY or choose Local backend")
		}
		model, err := newDeepSeekModel()
		return model, deepSeekModel, err
	}
}

func newDeepSeekModel() (llms.Model, error) {
	return openai.New(
		openai.WithToken(deepSeekAPIKey),
		openai.WithBaseURL(deepSeekBaseURL),
		openai.WithModel(deepSeekModel),
	)
}

func newLocalModel(ctx context.Context, modelID string) (llms.Model, string, error) {
	spec, err := localModelSpec(modelID)
	if err != nil {
		return nil, "", err
	}
	if err := localManager.EnsureRunning(ctx, spec); err != nil {
		return nil, "", err
	}
	model, err := openai.New(
		openai.WithToken("local"),
		openai.WithBaseURL("http://127.0.0.1:"+localLLMPort+"/v1"),
		openai.WithModel("local"),
	)
	return model, spec.ID, err
}
