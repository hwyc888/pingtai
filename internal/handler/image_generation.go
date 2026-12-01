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

func (h *Handler) GetImageModel(w http.ResponseWriter, r *http.Request) {
	repo := repository.NewImageModelRepository(h.DB)
	selection, err := repo.Selection(r.Context())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "读取图片模型设置失败")
		return
	}
	options, err := repo.Options(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取可用图片模型失败")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		selection = structImageModelSelection()
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"enabled": selection.Enabled,
		"provider_id": selection.ProviderID,
		"model_id": selection.ModelID,
		"options": options,
	}})
}

func structImageModelSelection() modelImageSelection {
	return modelImageSelection{}
}

type modelImageSelection struct {
	ProviderID int64
	ModelID string
	Enabled bool
}

func (h *Handler) SaveImageModel(w http.ResponseWriter, r *http.Request) {
	payload, err := readJSONMap(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	providerID := int64(intValue(payload["provider_id"], 0))
	modelID := strings.TrimSpace(stringValue(payload["model_id"]))
	enabled := payload["enabled"] == true
	if err := repository.NewImageModelRepository(h.DB).Save(r.Context(), providerID, modelID, enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "msg": "图片模型设置已保存"})
}

func (h *Handler) ImageGenerationStatus(w http.ResponseWriter, r *http.Request) {
	item, err := repository.NewImageModelRepository(h.DB).Active(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
			"enabled": false, "model": "", "provider": "",
		}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取图片生成状态失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "data": map[string]any{
		"enabled": true, "model": item.ModelID, "provider": item.ProviderName,
	}})
}

func (h *Handler) GenerateImage(w http.ResponseWriter, r *http.Request) {
	provider, err := repository.NewImageModelRepository(h.DB).Active(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		writeModelError(w, http.StatusServiceUnavailable, "No enabled image model is configured; ask an administrator to select an image model from the existing provider list", "server_error", "image_generation_not_configured", "")
		return
	}
	if err != nil {
		writeModelError(w, http.StatusInternalServerError, "Cannot read image model configuration", "server_error", "image_model_unavailable", "")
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
		if strings.TrimSpace(requestedModel) != "" && strings.TrimSpace(requestedModel) != provider.ModelID {
			writeModelError(w, http.StatusBadRequest, "The requested image model is not selected by the platform administrator", "invalid_request_error", "image_model_not_allowed", "model")
			return
		}
	}
	payload["model"], _ = json.Marshal(provider.ModelID)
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
		writeModelError(w, http.StatusBadGateway, "Cannot reach the configured image model provider", "api_error", "image_upstream_unavailable", "")
		return
	}
	proxyModelResponse(w, response)
}
