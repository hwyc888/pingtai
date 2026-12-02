package repository

import (
	"context"
	"testing"

	"pingtai/internal/database"
	"pingtai/internal/model"
)

func TestProviderRepositoryPersistsAndActivatesDefaultProvider(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := NewProviderRepository(db)
	id, err := repo.Save(ctx, model.Provider{
		Name: "test-provider", BaseURL: "https://api.example.com/v1",
		APIKey: "secret-key", DefaultModel: "chat-model",
		MaxOutputTokens: 2048, TimeoutSeconds: 90,
	})
	if err != nil {
		t.Fatalf("save provider: %v", err)
	}
	contextLength := int64(128000)
	outputLength := int64(8192)
	if err := repo.ReplaceModels(ctx, id, []model.ProviderModel{{
		ProviderID: id, ModelID: "chat-model", ContextLength: &contextLength,
		MaxOutputTokens: &outputLength, Enabled: true,
	}}); err != nil {
		t.Fatalf("save provider models: %v", err)
	}
	if err := repo.Activate(ctx, id); err != nil {
		t.Fatalf("activate provider: %v", err)
	}
	active, models, err := repo.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != id || active.APIKey != "secret-key" || active.DefaultModel != "chat-model" {
		t.Fatalf("unexpected active provider: %#v", active)
	}
	if len(models) != 1 || models[0].ModelID != "chat-model" || models[0].ContextLength == nil || *models[0].ContextLength != contextLength {
		t.Fatalf("unexpected active models: %#v", models)
	}
}

func TestProviderRepositoryCanAddManualModelWithoutDiscovery(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := NewProviderRepository(db)
	id, err := repo.Save(ctx, model.Provider{
		Name: "manual-provider", BaseURL: "https://api.example.com/v1",
		DefaultModel: "manual-chat-model", TimeoutSeconds: 90,
	})
	if err != nil {
		t.Fatal(err)
	}
	contextLength := int64(64000)
	if err := repo.UpdateModel(ctx, id, "manual-chat-model", &contextLength, nil, true); err != nil {
		t.Fatalf("insert manual model: %v", err)
	}
	models, err := repo.Models(ctx, id, false)
	if err != nil || len(models) != 1 || models[0].ModelID != "manual-chat-model" || !models[0].Enabled {
		t.Fatalf("manual model was not inserted: models=%#v err=%v", models, err)
	}
	if err := repo.UpdateModel(ctx, id, "manual-chat-model", &contextLength, nil, false); err != nil {
		t.Fatalf("update manual model: %v", err)
	}
	models, err = repo.Models(ctx, id, true)
	if err != nil || len(models) != 0 {
		t.Fatalf("disabled manual model should not be active: models=%#v err=%v", models, err)
	}
}

func TestProviderModelCapabilitiesSeparateChatFromImageModels(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := NewProviderRepository(db)
	id, err := repo.Save(ctx, model.Provider{Name: "shared-provider", BaseURL: "https://api.example.com/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateModelWithCapabilities(ctx, id, "chat-model", nil, nil, true, true, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateModelWithCapabilities(ctx, id, "image-model", nil, nil, true, false, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.Activate(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, activeModels, err := repo.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(activeModels) != 1 || activeModels[0].ModelID != "chat-model" {
		t.Fatalf("active chat provider exposed non-chat models: %#v", activeModels)
	}
	all, err := repo.Models(ctx, id, true)
	if err != nil || len(all) != 2 {
		t.Fatalf("could not list shared provider models: %#v %v", all, err)
	}
	for _, item := range all {
		if item.ModelID == "chat-model" && (!item.SupportsChat || item.SupportsImage) {
			t.Fatalf("chat model capability mismatch: %#v", item)
		}
		if item.ModelID == "image-model" && (item.SupportsChat || !item.SupportsImage) {
			t.Fatalf("image model capability mismatch: %#v", item)
		}
	}
}


func TestReplaceModelsRefreshesAutomaticCapabilitiesButPreservesManualOverrides(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := NewProviderRepository(db)
	providerID, err := repo.Save(ctx, model.Provider{Name: "auto-provider", BaseURL: "https://api.example.com/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceModels(ctx, providerID, []model.ProviderModel{
		{ModelID: "auto-model", Enabled: true, SupportsChat: true, CapabilitySource: "metadata"},
		{ModelID: "manual-model", Enabled: true, SupportsChat: true, CapabilitySource: "fallback"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateModelWithCapabilities(ctx, providerID, "manual-model", nil, nil, true, false, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceModels(ctx, providerID, []model.ProviderModel{
		{ModelID: "auto-model", Enabled: true, SupportsChat: false, SupportsImage: true, CapabilitySource: "provider_catalog"},
		{ModelID: "manual-model", Enabled: true, SupportsChat: true, SupportsImage: false, CapabilitySource: "metadata"},
	}); err != nil {
		t.Fatal(err)
	}
	models, err := repo.Models(ctx, providerID, false)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]model.ProviderModel)
	for _, item := range models {
		got[item.ModelID] = item
	}
	if got["auto-model"].SupportsChat || !got["auto-model"].SupportsImage || got["auto-model"].CapabilitySource != "provider_catalog" {
		t.Fatalf("automatic model capability was not refreshed: %#v", got["auto-model"])
	}
	if got["manual-model"].SupportsChat || !got["manual-model"].SupportsImage || got["manual-model"].CapabilitySource != "manual" {
		t.Fatalf("manual model override was not preserved: %#v", got["manual-model"])
	}
}
