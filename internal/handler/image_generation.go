package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"pingtai/internal/config"
	"pingtai/internal/repository"
	"pingtai/internal/service/openai"
)

func (h *Handler) ImageGenerationStatus(w http.ResponseWriter, r *http.Request) {
	repo := repository.NewImageModelRepository(h.DB)
	options, err := repo.Options(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取可用图片模型失败")
		return
	}
	if len(options) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
			"enabled": false, "model": "", "provider": "", "models": []any{},
		}})
		return
	}

	selected := options[0]
	if preferred, err := repo.Selection(r.Context()); err == nil && preferred.Enabled {
		for _, option := range options {
			if option.ProviderID == preferred.ProviderID && option.ModelID == preferred.ModelID {
				selected = option
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"enabled": true,
		"model": selected.ModelID,
		"provider": selected.ProviderName,
		"default_model": selected.ModelID,
		"default_provider_id": selected.ProviderID,
		"models": options,
	}})
}

func (h *Handler) GenerateImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		status := http.StatusBadRequest
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			status = http.StatusRequestEntityTooLarge
		}
		writeModelError(w, status, "Cannot read request body (maximum 10 MB)", "invalid_request_error", "invalid_body", "")
		return
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		writeModelError(w, http.StatusBadRequest, "Request body must be a JSON object", "invalid_request_error", "invalid_request", "")
		return
	}
	var prompt string
	if err := json.Unmarshal(payload["prompt"], &prompt); err != nil || strings.TrimSpace(prompt) == "" {
		writeModelError(w, http.StatusBadRequest, "prompt is required and must be a non-empty string", "invalid_request_error", "invalid_prompt", "prompt")
		return
	}

	requestedModel := ""
	if rawModel, exists := payload["model"]; exists {
		if err := json.Unmarshal(rawModel, &requestedModel); err != nil {
			writeModelError(w, http.StatusBadRequest, "model must be a string", "invalid_request_error", "invalid_model", "model")
			return
		}
		requestedModel = strings.TrimSpace(requestedModel)
	}
	requestedProviderID := int64(0)
	if rawProviderID, exists := payload["provider_id"]; exists {
		if err := json.Unmarshal(rawProviderID, &requestedProviderID); err != nil || requestedProviderID < 1 {
			writeModelError(w, http.StatusBadRequest, "provider_id must be a positive integer", "invalid_request_error", "invalid_provider_id", "provider_id")
			return
		}
	}

	repo := repository.NewImageModelRepository(h.DB)
	options, err := repo.Options(r.Context())
	if err != nil {
		writeModelError(w, http.StatusInternalServerError, "Cannot read enabled image models", "server_error", "image_model_unavailable", "")
		return
	}
	if len(options) == 0 {
		writeModelError(w, http.StatusServiceUnavailable, "No enabled image-capable model is configured; ask an administrator to enable an Image model in the provider model list", "server_error", "image_generation_not_configured", "")
		return
	}

	if requestedModel == "" {
		if requestedProviderID == 0 {
			if preferred, err := repo.Selection(r.Context()); err == nil && preferred.Enabled {
				for _, option := range options {
					if option.ProviderID == preferred.ProviderID && option.ModelID == preferred.ModelID {
						requestedProviderID = option.ProviderID
						requestedModel = option.ModelID
						break
					}
				}
			}
		}
		if requestedModel == "" {
			for _, option := range options {
				if requestedProviderID == 0 || option.ProviderID == requestedProviderID {
					requestedProviderID = option.ProviderID
					requestedModel = option.ModelID
					break
				}
			}
		}
		if requestedModel == "" {
			writeModelError(w, http.StatusBadRequest, "No enabled image model belongs to the requested provider", "invalid_request_error", "image_model_not_allowed", "model")
			return
		}
	}

	provider, err := repo.GetByModel(r.Context(), requestedProviderID, requestedModel)
	if errors.Is(err, repository.ErrAmbiguousImageModel) {
		writeModelError(w, http.StatusBadRequest, "This model ID is available from multiple providers; include provider_id to select the intended provider", "invalid_request_error", "image_model_ambiguous", "provider_id")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeModelError(w, http.StatusBadRequest, "The requested model is not enabled as an image model", "invalid_request_error", "image_model_not_allowed", "model")
		return
	}
	if err != nil {
		writeModelError(w, http.StatusInternalServerError, "Cannot resolve the selected image model", "server_error", "image_model_unavailable", "")
		return
	}

	payload["model"], _ = json.Marshal(provider.ModelID)
	delete(payload, "provider_id")
	body, err = json.Marshal(payload)
	if err != nil {
		writeModelError(w, http.StatusBadRequest, "Cannot encode image generation request", "invalid_request_error", "invalid_request", "")
		return
	}

	timeout := provider.TimeoutSeconds
	if timeout < 1 {
		timeout = 300
	}
	cfg := config.Defaults()
	cfg.OpenAIBaseURL = provider.BaseURL
	cfg.OpenAIAPIKey = provider.APIKey
	cfg.OpenAITimeout = time.Duration(timeout) * time.Second
	client := openai.NewClient(cfg)
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
	defer cancel()
	response, err := client.GenerateImage(ctx, body)
	if err != nil {
		writeModelError(w, http.StatusBadGateway, "Cannot reach the selected image model provider", "api_error", "image_upstream_unavailable", "")
		return
	}
	proxyModelResponse(w, response)
}
