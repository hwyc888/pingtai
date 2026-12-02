package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"pingtai/internal/model"
)

func TestParseProviderModelsReadsOptionalContextMetadata(t *testing.T) {
	body := []byte("{\"data\":[{\"id\":\"model-a\",\"context_length\":131072,\"max_output_tokens\":8192},{\"id\":\"model-b\"},{\"id\":\"model-a\"}]}")
	models, err := parseProviderModels(body, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("expected duplicate model IDs to be removed, got %d", len(models))
	}
	if models[0].ModelID != "model-a" || models[0].ContextLength == nil || *models[0].ContextLength != 131072 {
		t.Fatalf("context metadata was not parsed: %#v", models[0])
	}
	if models[1].ContextLength != nil {
		t.Fatalf("missing upstream context metadata should remain unknown: %#v", models[1])
	}
}

func TestParseProviderModelsDetectsModelCapabilities(t *testing.T) {
	body := []byte(`{"data":[
		{"id":"gpt-4o","architecture":{"output_modalities":["text"]}},
		{"id":"gpt-image-1","type":"model"},
		{"id":"vision-model","input_modalities":["text","image"],"output_modalities":["text"]},
		{"id":"dual-model","output_modalities":["text","image"],"endpoints":["/v1/chat/completions","/v1/images/generations"]},
		{"id":"embed-model","type":"embedding"},
		{"id":"legacy-chat-model"}
	]}`)
	models, err := parseProviderModels(body, 3)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]model.ProviderModel)
	for _, item := range models {
		got[item.ModelID] = item
	}
	if !got["gpt-4o"].SupportsChat || got["gpt-4o"].SupportsImage || got["gpt-4o"].CapabilitySource != "metadata" {
		t.Fatalf("text model metadata was not recognized: %#v", got["gpt-4o"])
	}
	if got["gpt-image-1"].SupportsChat || !got["gpt-image-1"].SupportsImage || got["gpt-image-1"].CapabilitySource != "heuristic" {
		t.Fatalf("known image model was not recognized: %#v", got["gpt-image-1"])
	}
	if !got["vision-model"].SupportsChat || got["vision-model"].SupportsImage {
		t.Fatalf("image input was incorrectly treated as image generation: %#v", got["vision-model"])
	}
	if !got["dual-model"].SupportsChat || !got["dual-model"].SupportsImage {
		t.Fatalf("dual-interface model was not recognized: %#v", got["dual-model"])
	}
	if got["embed-model"].SupportsChat || got["embed-model"].SupportsImage {
		t.Fatalf("embedding model was incorrectly classified as chat/image: %#v", got["embed-model"])
	}
	if !got["legacy-chat-model"].SupportsChat || got["legacy-chat-model"].CapabilitySource != "fallback" {
		t.Fatalf("OpenAI-compatible ID-only fallback changed: %#v", got["legacy-chat-model"])
	}
}

func TestOpenRouterDiscoveryUsesEndpointAndImageCatalogMetadata(t *testing.T) {
	body := []byte(`{"data":[
		{"id":"chat-only","architecture":{"output_modalities":["text"]},"endpoints":["/api/v1/chat/completions"]},
		{"id":"image-via-api","architecture":{"output_modalities":["image"]},"endpoints":["/api/v1/images"]},
		{"id":"image-via-chat","architecture":{"output_modalities":["image"]},"endpoints":["/api/v1/chat/completions"]}
	]}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	models, err := readOpenRouterModelResponse(response, 8)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]model.ProviderModel)
	for _, item := range models {
		got[item.ModelID] = item
	}
	if !got["chat-only"].SupportsChat || got["chat-only"].SupportsImage {
		t.Fatalf("OpenRouter chat endpoint classification failed: %#v", got["chat-only"])
	}
	if got["image-via-api"].SupportsChat || !got["image-via-api"].SupportsImage {
		t.Fatalf("OpenRouter image endpoint classification failed: %#v", got["image-via-api"])
	}
	if got["image-via-chat"].SupportsImage {
		t.Fatalf("chat-only image output should not be listed as direct Images API: %#v", got["image-via-chat"])
	}
}
