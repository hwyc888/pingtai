package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"pingtai/internal/model"
)

type ImageProviderRepository struct {
	db *sql.DB
}

func NewImageProviderRepository(db *sql.DB) *ImageProviderRepository {
	return &ImageProviderRepository{db: db}
}

func (r *ImageProviderRepository) Get(ctx context.Context) (model.ImageProvider, error) {
	var item model.ImageProvider
	var enabled int
	err := r.db.QueryRowContext(ctx, `
		SELECT base_url, api_key, model, enabled, timeout_seconds, updated_at
		FROM ai_image_provider WHERE id=1
	`).Scan(&item.BaseURL, &item.APIKey, &item.Model, &enabled, &item.TimeoutSeconds, &item.UpdatedAt)
	item.Enabled = enabled == 1
	return item, err
}

func (r *ImageProviderRepository) Save(ctx context.Context, item model.ImageProvider) error {
	item.BaseURL = strings.TrimSpace(item.BaseURL)
	item.Model = strings.TrimSpace(item.Model)
	if item.TimeoutSeconds <= 0 {
		item.TimeoutSeconds = 300
	}
	enabled := 0
	if item.Enabled {
		enabled = 1
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ai_image_provider
			(id, base_url, api_key, model, enabled, timeout_seconds, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			base_url=excluded.base_url,
			api_key=excluded.api_key,
			model=excluded.model,
			enabled=excluded.enabled,
			timeout_seconds=excluded.timeout_seconds,
			updated_at=excluded.updated_at
	`, item.BaseURL, item.APIKey, item.Model, enabled, item.TimeoutSeconds, time.Now())
	return err
}
