package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pingtai/internal/config"
	"pingtai/internal/database"
	"pingtai/internal/model"
	"pingtai/internal/repository"
)

func newImageGenerationTestHandler(t *testing.T, upstreamURL, apiKey, modelID string, enabled bool) *Handler {
	t.Helper()
	db, err := database.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if upstreamURL != "" && modelID != "" {
		providers := repository.NewProviderRepository(db)
		id, err := providers.Save(context.Background(), model.Provider{
			Name: "shared-image-and-chat-provider", BaseURL: upstreamURL, APIKey: apiKey, TimeoutSeconds: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := providers.UpdateModelWithCapabilities(context.Background(), id, modelID, nil, nil, true, false, true); err != nil {
			t.Fatal(err)
		}
		if err := repository.NewImageModelRepository(db).Save(context.Background(), id, modelID, enabled, 300); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Defaults()
	return &Handler{Config: &cfg, DB: db}
}

func TestGenerateImageUsesSharedProviderAndPreservesOpenAIResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer shared-secret" {
			t.Error("shared provider API key was not forwarded")
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		var modelID, prompt, size string
		_ = json.Unmarshal(payload["model"], &modelID)
		_ = json.Unmarshal(payload["prompt"], &prompt)
		_ = json.Unmarshal(payload["size"], &size)
		if _, exists := payload["provider_id"]; exists {
			t.Error("platform-only provider_id field was forwarded upstream")
		}
		if modelID != "image-model-v2" || prompt != "A blue bird" || size != "1024x1024" {
			t.Errorf("unexpected image request: model=%q prompt=%q size=%q", modelID, prompt, size)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"created":1796000000,"data":[{"b64_json":"aGVsbG8="}]}`)
	}))
	defer upstream.Close()

	app := newImageGenerationTestHandler(t, upstream.URL+"/v1", "shared-secret", "image-model-v2", true)
	request := httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"A blue bird","model":"image-model-v2","provider_id":1,"size":"1024x1024","quality":"medium"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "aGVsbG8=") {
		t.Fatalf("unexpected image response: %d %s", response.Code, response.Body.String())
	}
}

func TestGenerateImageRejectsDisabledModelAndUnselectedModel(t *testing.T) {
	app := newImageGenerationTestHandler(t, "", "", "", false)
	request := httptest.NewRequest(http.MethodPost, "/images/generations", strings.NewReader(`{"prompt":"hello"}`))
	response := httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured image model returned %d: %s", response.Code, response.Body.String())
	}

	app = newImageGenerationTestHandler(t, "https://images.example/v1", "secret", "configured-image-model", true)
	request = httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"hello","model":"another-model"}`))
	response = httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "image_model_not_allowed") {
		t.Fatalf("unselected image model was not rejected: %d %s", response.Code, response.Body.String())
	}
}

func TestImageGenerationStatusListsAllEnabledImageModelsWithoutSecrets(t *testing.T) {
	app := newImageGenerationTestHandler(t, "https://images.example/v1", "do-not-return-this-key", "image-model-v1", true)
	providers := repository.NewProviderRepository(app.DB)
	provider, err := providers.Get(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := providers.UpdateModelWithCapabilities(context.Background(), provider.ID, "chat-model-v1", nil, nil, true, true, false); err != nil {
		t.Fatal(err)
	}
	if err := providers.UpdateModelWithCapabilities(context.Background(), provider.ID, "image-model-v2", nil, nil, true, false, true); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/images/status", nil)
	response := httptest.NewRecorder()
	app.ImageGenerationStatus(response, request)
	body := response.Body.String()
	if response.Code != http.StatusOK || strings.Contains(body, "do-not-return-this-key") {
		t.Fatalf("image model status leaked a provider secret: %d %s", response.Code, body)
	}
	if !strings.Contains(body, "image-model-v1") || !strings.Contains(body, "image-model-v2") || strings.Contains(body, "chat-model-v1") {
		t.Fatalf("image model status did not return all and only image-capable models: %d %s", response.Code, body)
	}
}
func TestGenerateImageUsesProviderSelectedByUserWhenModelIDsRepeat(t *testing.T) {
	firstUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request was routed to the wrong provider")
		http.Error(w, "wrong provider", http.StatusBadGateway)
	}))
	defer firstUpstream.Close()
	secondUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer second-provider-secret" {
			t.Error("selected provider API key was not used")
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if string(payload["model"]) != `"shared-image-model"` {
			t.Errorf("selected model was not forwarded: %s", payload["model"])
		}
		if _, exists := payload["provider_id"]; exists {
			t.Error("provider_id was not stripped before upstream forwarding")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"c2Vjb25k"}]}`)
	}))
	defer secondUpstream.Close()

	db, err := database.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	providers := repository.NewProviderRepository(db)
	firstID, err := providers.Save(context.Background(), model.Provider{
		Name: "first-provider", BaseURL: firstUpstream.URL + "/v1", APIKey: "first-secret", TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := providers.Save(context.Background(), model.Provider{
		Name: "second-provider", BaseURL: secondUpstream.URL + "/v1", APIKey: "second-provider-secret", TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{firstID, secondID} {
		if err := providers.UpdateModelWithCapabilities(context.Background(), id, "shared-image-model", nil, nil, true, false, true); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Defaults()
	app := &Handler{Config: &cfg, DB: db}

	ambiguous := httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"A blue bird","model":"shared-image-model"}`))
	ambiguousResponse := httptest.NewRecorder()
	app.GenerateImage(ambiguousResponse, ambiguous)
	if ambiguousResponse.Code != http.StatusBadRequest || !strings.Contains(ambiguousResponse.Body.String(), "image_model_ambiguous") {
		t.Fatalf("duplicate model ID without provider_id was not rejected: %d %s", ambiguousResponse.Code, ambiguousResponse.Body.String())
	}

	request := httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"A blue bird","model":"shared-image-model","provider_id":2}`))
	response := httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "c2Vjb25k") {
		t.Fatalf("selected provider was not used: %d %s", response.Code, response.Body.String())
	}
}
