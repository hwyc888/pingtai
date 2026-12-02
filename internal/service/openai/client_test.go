package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"pingtai/internal/config"
)

func TestEndpointAcceptsCommonBaseURLFormats(t *testing.T) {
	for _, test := range []struct{ base, expected string }{
		{"https://provider.example", "https://provider.example/v1/chat/completions"},
		{"https://provider.example/v1/", "https://provider.example/v1/chat/completions"},
		{"https://provider.example/compatible-mode/v1", "https://provider.example/compatible-mode/v1/chat/completions"},
		{"https://provider.example/api/v3/chat/completions?version=test", "https://provider.example/api/v3/chat/completions?version=test"},
	} {
		actual, err := Endpoint(test.base, "chat/completions")
		if err != nil || actual != test.expected {
			t.Fatalf("base=%s endpoint=%s err=%v", test.base, actual, err)
		}
	}
	actual, err := Endpoint("https://provider.example/api/v3/chat/completions", "models")
	if err != nil || actual != "https://provider.example/api/v3/models" {
		t.Fatalf("unexpected models endpoint: %s %v", actual, err)
	}
}

func TestClientPreservesFullContextToolsMultimodalAndVendorParameters(t *testing.T) {
	body := []byte(`{
		"model":"requested-model",
		"messages":[
			{"role":"developer","content":"Follow instructions"},
			{"role":"user","content":[{"type":"text","text":"remember this image"},{"type":"image_url","image_url":{"url":"https://image.example/a.png","detail":"low"}}]},
			{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"weather","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"call_1","content":"sunny"},
			{"role":"user","content":"what did the tool say?"}
		],
		"tools":[{"type":"function","function":{"name":"weather","parameters":{"type":"object"}}}],
		"tool_choice":"auto","max_completion_tokens":100,"temperature":0.2,
		"response_format":{"type":"json_object"},"seed":9007199254740993,
		"stream":true,"stream_options":{"include_usage":true},"vendor_extension":{"enable_thinking":false}
	}`)
	var expected map[string]json.RawMessage
	if err := json.Unmarshal(body, &expected); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/compatible-mode/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer upstream-secret" {
			t.Errorf("incorrect upstream path or credentials")
		}
		var actual map[string]json.RawMessage
		if err := json.NewDecoder(request.Body).Decode(&actual); err != nil {
			t.Error(err)
		}
		if len(actual) != len(expected) {
			t.Errorf("parameters were added or removed: %v", actual)
		}
		for key, expectedValue := range expected {
			var expectedJSON, actualJSON any
			// Decode into interface only for structural comparison; verify large integers as raw JSON separately.
			_ = json.Unmarshal(expectedValue, &expectedJSON)
			_ = json.Unmarshal(actual[key], &actualJSON)
			if !reflect.DeepEqual(expectedJSON, actualJSON) {
				t.Errorf("parameter %s changed", key)
			}
		}
		if string(actual["seed"]) != "9007199254740993" {
			t.Error("large integer lost precision")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	cfg := config.Defaults()
	cfg.OpenAIBaseURL = server.URL + "/compatible-mode/v1"
	cfg.OpenAIAPIKey = "upstream-secret"
	cfg.OpenAIModel = "default-must-not-override"
	cfg.ContextTurns = 1
	cfg.OpenAISystemPrompt = "must-not-inject"
	cfg.OpenAIMaxTokens = 1000
	response, err := NewClient(cfg).Do(context.Background(), body)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal(response.StatusCode)
	}
}

func TestClientDefaultsAndInvalidRequests(t *testing.T) {
	cfg := config.Defaults()
	cfg.OpenAIModel = "default-model"
	client := NewClient(cfg)
	normalized, err := client.normalizeBody([]byte(`{"messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	_ = json.Unmarshal(normalized, &result)
	if string(result["model"]) != `"default-model"` || len(result) != 2 {
		t.Fatalf("unexpected injected defaults: %s", normalized)
	}
	for _, invalid := range []string{
		`null`, `[]`, `{}`, `{"messages":[]}`, `{"messages":[null]}`,
		`{"messages":[{"role":123}]}`, `{"messages":[{"role":"user"}],"model":123}`,
		`{"messages":[{"role":"user"}],"stream":"true"}`,
	} {
		_, err := client.normalizeBody([]byte(invalid))
		var requestError *RequestError
		if !errors.As(err, &requestError) {
			t.Errorf("invalid request was not classified correctly: %s, %v", invalid, err)
		}
	}
}

func TestClientGenerateImageUsesImagesGenerationsEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected image endpoint: %s", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer image-key" {
			t.Error("image API key was not forwarded")
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if string(payload["prompt"]) != `"A small red kite"` {
			t.Errorf("prompt changed: %s", payload["prompt"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"aGVsbG8="}]}`)
	}))
	defer server.Close()

	cfg := config.Defaults()
	cfg.OpenAIBaseURL = server.URL + "/v1"
	cfg.OpenAIAPIKey = "image-key"
	response, err := NewClient(cfg).GenerateImage(context.Background(), []byte(`{"model":"image-model","prompt":"A small red kite"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("unexpected image response status: %d", response.StatusCode)
	}
}

func TestClientModelsWithQueryAndImageModelsUseExpectedRoutes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", request.Method)
		}
		if request.URL.Path == "/v1/models" {
			if request.URL.Query().Get("output_modalities") != "all" {
				t.Errorf("missing model query: %s", request.URL.RawQuery)
			}
		} else if request.URL.Path == "/v1/images/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"id":"image-model"}]}`)
			return
		} else {
			t.Errorf("unexpected model route: %s", request.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"chat-model"}]}`)
	}))
	defer server.Close()
	cfg := config.Defaults()
	cfg.OpenAIBaseURL = server.URL + "/v1"
	client := NewClient(cfg)
	models, err := client.ModelsWithQuery(context.Background(), url.Values{"output_modalities": []string{"all"}})
	if err != nil {
		t.Fatal(err)
	}
	models.Body.Close()
	images, err := client.ImageModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer images.Body.Close()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestClientGenerateImageUsesOpenRouterImagesEndpoint(t *testing.T) {
	cfg := config.Defaults()
	cfg.OpenAIBaseURL = "https://openrouter.ai/api/v1"
	cfg.OpenAIAPIKey = "openrouter-secret"
	var requestPath string
	var requestBody map[string]json.RawMessage
	client := &Client{
		cfg: cfg,
		client: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			requestPath = request.URL.Path
			if request.Header.Get("Authorization") != "Bearer openrouter-secret" {
				t.Error("OpenRouter API key was not forwarded")
			}
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(body, &requestBody); err != nil {
				t.Fatal(err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"data":[{"b64_json":"aGVsbG8="}]}`)),
				Request: request,
			}, nil
		})},
	}
	response, err := client.GenerateImage(context.Background(), []byte(`{"model":"seedream-4.5","prompt":"A red panda","size":"auto","quality":"high"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if requestPath != "/api/v1/images" {
		t.Fatalf("OpenRouter image request used the wrong endpoint: %s", requestPath)
	}
	if _, exists := requestBody["size"]; exists {
		t.Fatalf("unsupported auto size should be omitted for OpenRouter: %s", requestBody["size"])
	}
	if string(requestBody["model"]) != `"seedream-4.5"` || string(requestBody["quality"]) != `"high"` {
		t.Fatalf("image request fields changed unexpectedly: %#v", requestBody)
	}
}
