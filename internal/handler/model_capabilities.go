package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"pingtai/internal/model"
	"pingtai/internal/service/openai"
)

func discoverProviderModels(ctx context.Context, client *openai.Client, baseURL string, providerID int64) ([]model.ProviderModel, error) {
	host := providerHost(baseURL)
	switch {
	case strings.Contains(host, "siliconflow"):
		chatResponse, chatErr := client.ModelsWithQuery(ctx, url.Values{"sub_type": []string{"chat"}})
		imageResponse, imageErr := client.ModelsWithQuery(ctx, url.Values{"type": []string{"image"}})
		if chatErr == nil && imageErr == nil {
			chatModels, chatParseErr := readProviderModelResponse(chatResponse, providerID)
			imageModels, imageParseErr := readProviderModelResponse(imageResponse, providerID)
			if chatParseErr == nil && imageParseErr == nil {
				markProviderCatalog(chatModels, true, false)
				markProviderCatalog(imageModels, false, true)
				return mergeProviderModels(chatModels, imageModels), nil
			}
		}
		// Fall back to the provider's regular OpenAI-compatible catalog if a filter
		// is unavailable on a compatible gateway or account.
		response, err := client.Models(ctx)
		if err != nil {
			return nil, errors.New("连接上游模型列表失败")
		}
		return readProviderModelResponse(response, providerID)

	case strings.Contains(host, "openrouter.ai"):
		response, err := client.ModelsWithQuery(ctx, url.Values{"output_modalities": []string{"all"}})
		if err != nil {
			return nil, errors.New("连接 OpenRouter 全量模型目录失败")
		}
		models, err := readOpenRouterModelResponse(response, providerID)
		if err != nil {
			return nil, err
		}
		imageResponse, imageErr := client.ImageModels(ctx)
		if imageErr == nil {
			imageModels, parseErr := readProviderModelResponse(imageResponse, providerID)
			if parseErr == nil {
				markProviderCatalog(imageModels, false, true)
				models = mergeProviderModels(models, imageModels)
			}
		}
		return models, nil

	default:
		response, err := client.Models(ctx)
		if err != nil {
			return nil, errors.New("连接上游模型列表失败")
		}
		return readProviderModelResponse(response, providerID)
	}
}

func providerHost(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

func readProviderModelResponse(response *http.Response, providerID int64) ([]model.ProviderModel, error) {
	if response == nil {
		return nil, errors.New("上游没有返回模型列表")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 {
		return nil, errors.New("上游模型列表读取失败或超过 4 MB")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("上游模型目录返回 HTTP " + strconv.Itoa(response.StatusCode))
	}
	return parseProviderModels(body, providerID)
}

func readOpenRouterModelResponse(response *http.Response, providerID int64) ([]model.ProviderModel, error) {
	if response == nil {
		return nil, errors.New("OpenRouter 没有返回模型列表")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 {
		return nil, errors.New("OpenRouter 模型列表读取失败或超过 4 MB")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("OpenRouter 全量模型目录返回 HTTP " + strconv.Itoa(response.StatusCode))
	}
	var payload struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, errors.New("OpenRouter 模型目录不是有效 JSON")
	}
	items := make([]model.ProviderModel, 0, len(payload.Data))
	seen := make(map[string]bool)
	for _, raw := range payload.Data {
		id := rawString(raw["id"])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		endpoints := strings.Join(rawStrings(raw["endpoints"]), " ")
		chat := strings.Contains(strings.ToLower(endpoints), "/api/v1/chat/completions") ||
			strings.Contains(strings.ToLower(endpoints), "/chat/completions")
		image := strings.Contains(strings.ToLower(endpoints), "/api/v1/images") ||
			strings.Contains(strings.ToLower(endpoints), "/images/generations")
		source := "metadata"
		if !chat && !image {
			chat, image, source = inferModelCapabilities(raw, id)
		}
		items = append(items, model.ProviderModel{
			ProviderID: providerID, ModelID: id, Enabled: true,
			SupportsChat: chat, SupportsImage: image, CapabilitySource: source,
			ContextLength: firstInt64(raw, "context_length", "context_window", "max_model_len", "max_input_tokens", "context_length_tokens"),
			MaxOutputTokens: firstInt64(raw, "max_output_tokens", "max_completion_tokens", "max_tokens"),
		})
	}
	return items, nil
}

func parseProviderModels(body []byte, providerID int64) ([]model.ProviderModel, error) {
	var payload struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, errors.New("上游模型列表不是有效的 OpenAI 兼容 JSON")
	}
	items := make([]model.ProviderModel, 0, len(payload.Data))
	seen := make(map[string]bool)
	for _, raw := range payload.Data {
		id := rawString(raw["id"])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		supportsChat, supportsImage, source := inferModelCapabilities(raw, id)
		items = append(items, model.ProviderModel{
			ProviderID: providerID, ModelID: id, Enabled: true,
			SupportsChat: supportsChat, SupportsImage: supportsImage, CapabilitySource: source,
			ContextLength: firstInt64(raw, "context_length", "context_window", "max_model_len", "max_input_tokens", "context_length_tokens"),
			MaxOutputTokens: firstInt64(raw, "max_output_tokens", "max_completion_tokens", "max_tokens"),
		})
	}
	return items, nil
}

func inferModelCapabilities(raw map[string]json.RawMessage, modelID string) (bool, bool, string) {
	var supportsChat, supportsImage, explicit bool
	var nonChatTask, imageTask, chatEndpoint bool
	applyValue := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		switch {
		case value == "chat", value == "text", value == "text-generation", value == "language-model":
			supportsChat, explicit = true, true
		case value == "image", value == "text-to-image", value == "image-to-image",
			value == "image-generation", value == "image_generation", value == "text_to_image":
			supportsImage, explicit = true, true
			if strings.Contains(value, "to-image") || strings.Contains(value, "image-generation") || value == "image_generation" || value == "text_to_image" {
				imageTask = true
			}
		case value == "embedding", value == "embeddings", value == "rerank", value == "reranker",
			value == "audio", value == "video", value == "text-to-video":
			explicit = true
			nonChatTask = true
		}
	}
	for _, key := range []string{"type", "sub_type", "task", "task_type", "model_type", "modality"} {
		for _, value := range rawStrings(raw[key]) {
			applyValue(value)
		}
	}
	for _, key := range []string{"output_modalities", "output_modality"} {
		for _, value := range rawStrings(raw[key]) {
			applyValue(value)
		}
	}
	architecture := rawObject(raw["architecture"])
	for _, value := range rawStrings(architecture["output_modalities"]) {
		applyValue(value)
	}
	for _, value := range rawStrings(architecture["modality"]) {
		if strings.Contains(value, "->") {
			output := strings.SplitN(value, "->", 2)[1]
			for _, part := range strings.FieldsFunc(output, func(r rune) bool { return r == '+' || r == ',' || r == ' ' }) {
				applyValue(part)
			}
		}
	}
	for _, key := range []string{"endpoints", "supported_endpoints", "api_endpoints"} {
		for _, endpoint := range rawStrings(raw[key]) {
			lower := strings.ToLower(endpoint)
			if strings.Contains(lower, "chat/completions") {
				supportsChat, explicit, chatEndpoint = true, true, true
			}
			if strings.Contains(lower, "images/generations") || strings.Contains(lower, "/api/v1/images") {
				supportsImage, explicit = true, true
			}
		}
	}
	capabilities := rawObject(raw["capabilities"])
	for key, target := range map[string]*bool{
		"chat": &supportsChat, "chat_completion": &supportsChat, "chat_completions": &supportsChat,
		"supports_chat": &supportsChat, "text_generation": &supportsChat,
		"image": &supportsImage, "images": &supportsImage, "image_generation": &supportsImage,
		"text_to_image": &supportsImage, "supports_image": &supportsImage,
	} {
		if value, exists := capabilities[key]; exists {
			var enabled bool
			if json.Unmarshal(value, &enabled) == nil {
				explicit = true
				*target = *target || enabled
			}
		}
	}
	if nonChatTask && !chatEndpoint {
		supportsChat = false
	}
	if imageTask && !chatEndpoint {
		supportsChat = false
	}
	if explicit {
		return supportsChat, supportsImage, "metadata"
	}

	lowerID := strings.ToLower(modelID)
	if containsAny(lowerID, "dall-e", "gpt-image", "stable-diffusion", "sdxl", "sd3", "flux.", "flux-", "kolors",
		"seedream", "imagen", "ideogram", "recraft", "qwen-image", "cogview", "pixart", "hunyuan-image",
		"hidream", "playground-v", "z-image", "nano-banana", "imagegen", "text-to-image") {
		return false, true, "heuristic"
	}
	if containsAny(lowerID, "embedding", "embed-", "rerank", "reranker", "whisper", "tts-") {
		return false, false, "heuristic"
	}
	// Many OpenAI-compatible /models endpoints expose IDs only. Keep these
	// usable as chat models, but mark the classification as a fallback rather
	// than pretending the upstream explicitly advertised chat capability.
	return true, false, "fallback"
}

func rawObject(raw json.RawMessage) map[string]json.RawMessage {
	var result map[string]json.RawMessage
	_ = json.Unmarshal(raw, &result)
	return result
}

func rawString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	return ""
}

func rawStrings(raw json.RawMessage) []string {
	if value := rawString(raw); value != "" {
		return []string{value}
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, item := range values {
		if value := rawString(item); value != "" {
			result = append(result, value)
			continue
		}
		object := rawObject(item)
		for _, key := range []string{"type", "name", "id"} {
			if value := rawString(object[key]); value != "" {
				result = append(result, value)
				break
			}
		}
	}
	return result
}

func markProviderCatalog(items []model.ProviderModel, supportsChat, supportsImage bool) {
	for i := range items {
		items[i].SupportsChat = supportsChat
		items[i].SupportsImage = supportsImage
		items[i].CapabilitySource = "provider_catalog"
	}
}

func mergeProviderModels(lists ...[]model.ProviderModel) []model.ProviderModel {
	result := make([]model.ProviderModel, 0)
	indices := make(map[string]int)
	for _, list := range lists {
		for _, item := range list {
			index, exists := indices[item.ModelID]
			if !exists {
				indices[item.ModelID] = len(result)
				result = append(result, item)
				continue
			}
			current := &result[index]
			current.SupportsChat = current.SupportsChat || item.SupportsChat
			current.SupportsImage = current.SupportsImage || item.SupportsImage
			if capabilitySourceRank(item.CapabilitySource) > capabilitySourceRank(current.CapabilitySource) {
				current.CapabilitySource = item.CapabilitySource
			}
			if current.ContextLength == nil {
				current.ContextLength = item.ContextLength
			}
			if current.MaxOutputTokens == nil {
				current.MaxOutputTokens = item.MaxOutputTokens
			}
		}
	}
	return result
}

func capabilitySourceRank(source string) int {
	switch source {
	case "provider_catalog":
		return 4
	case "metadata":
		return 3
	case "heuristic":
		return 2
	case "fallback":
		return 1
	default:
		return 0
	}
}

func containsAny(value string, patterns ...string) bool {
	for _, pattern := range patterns {
		if strings.Contains(value, pattern) {
			return true
		}
	}
	return false
}
