package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pingtai/internal/config"
	"pingtai/internal/database"
	"pingtai/internal/handler"
	"pingtai/internal/model"
	"pingtai/internal/repository"
	authservice "pingtai/internal/service/auth"
)

func TestImageGenerationRoutesAcceptPlatformAPIKey(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer image-upstream-key" {
			t.Error("platform API key was forwarded instead of the image provider key")
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if string(payload["model"]) != `"test-image-model"` {
			t.Errorf("configured image model was not applied: %s", payload["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"aGVsbG8="}]}`)
	}))
	defer upstream.Close()

	db, err := database.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := repository.NewImageProviderRepository(db).Save(context.Background(), model.ImageProvider{
		BaseURL: upstream.URL + "/v1", APIKey: "image-upstream-key", Model: "test-image-model",
		Enabled: true, TimeoutSeconds: 10,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults()
	cfg.ModelAPIKey = "platform-api-key"
	tokens := authservice.NewService(nil, strings.Repeat("test-secret-", 4), time.Minute, time.Hour)
	app := &handler.Handler{Config: &cfg, DB: db, Auth: tokens}
	router := NewRouter(&cfg, app)

	for _, path := range []string{"/v1/images/generations", "/api/v1/images/generations"} {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"prompt":"A test image"}`))
		request.Header.Set("X-API-Key", "platform-api-key")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "aGVsbG8=") {
			t.Fatalf("image route %s failed: %d %s", path, response.Code, response.Body.String())
		}
	}
}
