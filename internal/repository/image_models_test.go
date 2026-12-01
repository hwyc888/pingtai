package repository

import (
	"context"
	"database/sql"
	"testing"

	"pingtai/internal/database"
	"pingtai/internal/model"
)

func TestImageModelRepositoryUsesSharedProviderAndOnlyImageCapableModels(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	providers := NewProviderRepository(db)
	providerID, err := providers.Save(ctx, model.Provider{
		Name: "one-provider", BaseURL: "https://shared.example/v1", APIKey: "one-shared-key", TimeoutSeconds: 120,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := providers.UpdateModelWithCapabilities(ctx, providerID, "chat-only", nil, nil, true, true, false); err != nil {
		t.Fatal(err)
	}
	if err := providers.UpdateModelWithCapabilities(ctx, providerID, "image-only", nil, nil, true, false, true); err != nil {
		t.Fatal(err)
	}
	repo := NewImageModelRepository(db)
	options, err := repo.Options(ctx)
	if err != nil || len(options) != 1 || options[0].ModelID != "image-only" || options[0].ProviderID != providerID {
		t.Fatalf("unexpected image model options: %#v %v", options, err)
	}
	if err := repo.Save(ctx, providerID, "chat-only", true, 300); err == nil {
		t.Fatal("chat-only model was accepted for image generation")
	}
	if err := repo.Save(ctx, providerID, "image-only", true, 300); err != nil {
		t.Fatal(err)
	}
	active, err := repo.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if active.ProviderID != providerID || active.BaseURL != "https://shared.example/v1" || active.APIKey != "one-shared-key" || active.ModelID != "image-only" || active.TimeoutSeconds != 300 {
		t.Fatalf("image model did not reuse provider credentials: %#v", active)
	}
}

func TestLegacyImageProviderSettingsMigrateIntoSharedProvider(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO ai_image_provider (id,base_url,api_key,model,enabled,timeout_seconds,updated_at)
		VALUES (1,'https://legacy-image.example/v1','legacy-key','legacy-image-model',1,240,CURRENT_TIMESTAMP)
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("rerun idempotent migrations: %v", err)
	}
	active, err := NewImageModelRepository(db).Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if active.BaseURL != "https://legacy-image.example/v1" || active.APIKey != "legacy-key" || active.ModelID != "legacy-image-model" || active.TimeoutSeconds != 240 {
		t.Fatalf("legacy image provider was not migrated: %#v", active)
	}
	if err := NewImageModelRepository(db).Save(ctx, 0, "", false, 300); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("rerun migrations after clearing image selection: %v", err)
	}
	if _, err := NewImageModelRepository(db).Active(ctx); err != sql.ErrNoRows {
		t.Fatalf("legacy migration unexpectedly re-enabled a cleared image selection: %v", err)
	}
	providers, err := NewProviderRepository(db).List(ctx)
	if err != nil || len(providers) != 1 || providers[0].Name != "图片模型迁移-1" {
		t.Fatalf("legacy provider was not moved to shared provider list: %#v %v", providers, err)
	}
	var legacyBaseURL, legacyKey, legacyModel string
	if err := db.QueryRowContext(ctx, "SELECT base_url,api_key,model FROM ai_image_provider WHERE id=1").Scan(&legacyBaseURL, &legacyKey, &legacyModel); err != nil {
		t.Fatal(err)
	}
	if legacyBaseURL != "" || legacyKey != "" || legacyModel != "" {
		t.Fatalf("legacy provider secrets were not cleared after migration: %q %q %q", legacyBaseURL, legacyKey, legacyModel)
	}
	if err := NewProviderRepository(db).Delete(ctx, providers[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("rerun migrations after deleting migrated provider: %v", err)
	}
	providers, err = NewProviderRepository(db).List(ctx)
	if err != nil || len(providers) != 0 {
		t.Fatalf("deleted legacy provider was resurrected by migration: %#v %v", providers, err)
	}
}

func TestImageModelSelectionMissingReturnsNoRows(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err = NewImageModelRepository(db).Selection(ctx)
	if err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestGetByModelSelectsProviderAndHandlesDuplicateModelIDs(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	providers := NewProviderRepository(db)
	firstID, err := providers.Save(ctx, model.Provider{
		Name: "image-provider-one", BaseURL: "https://one.example/v1", APIKey: "one-secret", TimeoutSeconds: 111,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := providers.Save(ctx, model.Provider{
		Name: "image-provider-two", BaseURL: "https://two.example/v1", APIKey: "two-secret", TimeoutSeconds: 222,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{firstID, secondID} {
		if err := providers.UpdateModelWithCapabilities(ctx, id, "same-image-model", nil, nil, true, false, true); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewImageModelRepository(db)
	if _, err := repo.GetByModel(ctx, 0, "same-image-model"); err != ErrAmbiguousImageModel {
		t.Fatalf("expected ambiguous model error, got %v", err)
	}
	selected, err := repo.GetByModel(ctx, secondID, "same-image-model")
	if err != nil {
		t.Fatal(err)
	}
	if selected.ProviderID != secondID || selected.APIKey != "two-secret" || selected.BaseURL != "https://two.example/v1" || selected.TimeoutSeconds != 222 {
		t.Fatalf("model selection did not resolve its owning provider: %#v", selected)
	}
}
