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
	"pingtai/internal/model"
	"pingtai/internal/repository"
	"pingtai/internal/service/openai"
)

func (h *Handler) imageProviderRepository() *repository.ImageProviderRepository {
	return repository.NewImageProviderRepository(h.DB)
}

func imageProviderResponse(item model.ImageProvider) map[string]any {
	return map[string]any{
		"enabled": item.Enabled,
		"base_url": item.BaseURL,
		"model": item.Model,
		"timeout_seconds": item.TimeoutSeconds,
		"has_api_key": strings.TrimSpace(item.APIKey) != "",
	}
}

func (h *Handler) GetImageProvider(w http.ResponseWriter, r *http.Request) {
	item, err := h.imageProviderRepository().Get(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		item.TimeoutSeconds = 300
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": imageProviderResponse(item)})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取图片生成配置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": imageProviderResponse(item)})
}

func (h *Handler) SaveImageProvider(w http.ResponseWriter, r *http.Request) {
	payload, err := readJSONMap(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}

	item := model.ImageProvider{
		BaseURL: strings.TrimSpace(stringValue(payload["base_url"])),
		APIKey: strings.TrimSpace(stringValue(payload["api_key"])),
		Model: strings.TrimSpace(stringValue(payload["model"])),
		Enabled: payload["enabled"] == true,
		TimeoutSeconds: intValue(payload["timeout_seconds"], 300),
	}
	if item.TimeoutSeconds < 1 || item.TimeoutSeconds > 3600 {
		writeError(w, http.StatusBadRequest, "图片生成超时必须在 1 到 3600 秒之间")
		return
	}
	if len(item.BaseURL) > 2048 || len(item.Model) > 200 || len(item.APIKey) > 8192 {
		writeError(w, http.StatusBadRequest, "图片生成配置字段过长")
		return
	}
	if item.BaseURL != "" {
		if _, err := openai.Endpoint(item.BaseURL, "images/generations"); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if item.Enabled && (item.BaseURL == "" || item.Model == "") {
		writeError(w, http.StatusBadRequest, "启用图片生成前，请填写 API Base URL 和图片模型 ID")
		return
	}

	existing, existingErr := h.imageProviderRepository().Get(r.Context())
	if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "读取现有图片生成密钥失败")
		return
	}
	if item.APIKey == "" && existingErr == nil {
		item.APIKey = existing.APIKey
	}
	if err := h.imageProviderRepository().Save(r.Context(), item); err != nil {
		writeError(w, http.StatusInternalServerError, "保存图片生成配置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": imageProviderResponse(item)})
}

func (h *Handler) ImageGenerationStatus(w http.ResponseWriter, r *http.Request) {
	item, err := h.imageProviderRepository().Get(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{"enabled": false, "model": ""}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取图片生成状态失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"enabled": item.Enabled, "model": item.Model,
	}})
}

func (h *Handler) GenerateImage(w http.ResponseWriter, r *http.Request) {
	provider, err := h.imageProviderRepository().Get(r.Context())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeModelError(w, http.StatusInternalServerError, "Cannot read image provider configuration", "server_error", "image_provider_unavailable", "")
		return
	}
	if err != nil || !provider.Enabled || strings.TrimSpace(provider.Model) == "" || strings.TrimSpace(provider.BaseURL) == "" {
		writeModelError(w, http.StatusServiceUnavailable, "Image generation is not configured or enabled; contact the platform administrator", "server_error", "image_generation_not_configured", "")
		return
	}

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
	if rawModel, exists := payload["model"]; exists {
		var requestedModel string
		if err := json.Unmarshal(rawModel, &requestedModel); err != nil {
			writeModelError(w, http.StatusBadRequest, "model must be a string", "invalid_request_error", "invalid_model", "model")
			return
		}
		if strings.TrimSpace(requestedModel) != "" && strings.TrimSpace(requestedModel) != provider.Model {
			writeModelError(w, http.StatusBadRequest, "The requested image model is not enabled on this platform", "invalid_request_error", "image_model_not_allowed", "model")
			return
		}
	}
	payload["model"], _ = json.Marshal(provider.Model)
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
		writeModelError(w, http.StatusBadGateway, "Cannot reach the configured image generation service", "api_error", "image_upstream_unavailable", "")
		return
	}
	proxyModelResponse(w, response)
}
