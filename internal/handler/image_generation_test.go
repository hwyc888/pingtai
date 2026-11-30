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

func newImageGenerationTestHandler(t *testing.T, provider model.ImageProvider) *Handler {
	t.Helper()
	db, err := database.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if provider.BaseURL != "" || provider.Model != "" || provider.Enabled {
		if err := repository.NewImageProviderRepository(db).Save(context.Background(), provider); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Defaults()
	return &Handler{Config: &cfg, DB: db}
}

func TestGenerateImageUsesIndependentImageProviderAndPreservesOpenAIResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer image-secret" {
			t.Error("image provider API key was not forwarded")
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		var modelID, prompt, size string
		_ = json.Unmarshal(payload["model"], &modelID)
		_ = json.Unmarshal(payload["prompt"], &prompt)
		_ = json.Unmarshal(payload["size"], &size)
		if modelID != "image-model-v2" || prompt != "A blue bird" || size != "1024x1024" {
			t.Errorf("unexpected image request: model=%q prompt=%q size=%q", modelID, prompt, size)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"created":1796000000,"data":[{"b64_json":"aGVsbG8="}]}`)
	}))
	defer upstream.Close()

	app := newImageGenerationTestHandler(t, model.ImageProvider{
		BaseURL: upstream.URL + "/v1", APIKey: "image-secret", Model: "image-model-v2",
		Enabled: true, TimeoutSeconds: 10,
	})
	request := httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"A blue bird","size":"1024x1024","quality":"medium"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "aGVsbG8=") {
		t.Fatalf("unexpected image response: %d %s", response.Code, response.Body.String())
	}
}

func TestGenerateImageRejectsDisabledProviderAndUnconfiguredModel(t *testing.T) {
	app := newImageGenerationTestHandler(t, model.ImageProvider{})
	request := httptest.NewRequest(http.MethodPost, "/images/generations", strings.NewReader(`{"prompt":"hello"}`))
	response := httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled image provider returned %d: %s", response.Code, response.Body.String())
	}

	app = newImageGenerationTestHandler(t, model.ImageProvider{
		BaseURL: "https://images.example/v1", Model: "configured-image-model", Enabled: true,
	})
	request = httptest.NewRequest(http.MethodPost, "/images/generations",
		strings.NewReader(`{"prompt":"hello","model":"another-model"}`))
	response = httptest.NewRecorder()
	app.GenerateImage(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "image_model_not_allowed") {
		t.Fatalf("unconfigured image model was not rejected: %d %s", response.Code, response.Body.String())
	}
}

func TestImageProviderAdminSettingsNeverReturnSecretAndPreserveBlankKey(t *testing.T) {
	app := newImageGenerationTestHandler(t, model.ImageProvider{
		BaseURL: "https://images.example/v1", APIKey: "keep-this-secret",
		Model: "image-model-v1", Enabled: true, TimeoutSeconds: 300,
	})
	request := httptest.NewRequest(http.MethodGet, "/admin/image-provider", nil)
	response := httptest.NewRecorder()
	app.GetImageProvider(response, request)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "keep-this-secret") || !strings.Contains(response.Body.String(), `"has_api_key":true`) {
		t.Fatalf("image provider response leaked or hid key status: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/admin/image-provider/save",
		strings.NewReader(`{"base_url":"https://images.example/v1","model":"image-model-v2","enabled":true,"timeout_seconds":300,"api_key":""}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	app.SaveImageProvider(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("save image provider failed: %d %s", response.Code, response.Body.String())
	}
	saved, err := app.imageProviderRepository().Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if saved.APIKey != "keep-this-secret" || saved.Model != "image-model-v2" {
		t.Fatalf("blank key did not preserve saved secret: %#v", saved)
	}
}
