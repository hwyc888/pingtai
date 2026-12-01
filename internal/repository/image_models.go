package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"pingtai/internal/model"
)

type ImageModelRepository struct {
	db *sql.DB
}

func NewImageModelRepository(db *sql.DB) *ImageModelRepository {
	return &ImageModelRepository{db: db}
}

func (r *ImageModelRepository) Selection(ctx context.Context) (model.ImageModelSelection, error) {
	var item model.ImageModelSelection
	var enabled int
	err := r.db.QueryRowContext(ctx, `
		SELECT provider_id, model_id, enabled, timeout_seconds
		FROM ai_image_model_config WHERE id=1
	`).Scan(&item.ProviderID, &item.ModelID, &enabled, &item.TimeoutSeconds)
	item.Enabled = enabled == 1
	return item, err
}

func (r *ImageModelRepository) Options(ctx context.Context) ([]model.ImageModelOption, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT pm.provider_id, p.name, pm.model_id
		FROM ai_provider_model pm
		JOIN ai_provider p ON p.id=pm.provider_id
		JOIN ai_provider_model_capability cap
			ON cap.provider_id=pm.provider_id AND cap.model_id=pm.model_id
		WHERE pm.enabled=1 AND cap.supports_image=1
		ORDER BY p.active DESC, p.name, pm.model_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.ImageModelOption, 0)
	for rows.Next() {
		var item model.ImageModelOption
		if err := rows.Scan(&item.ProviderID, &item.ProviderName, &item.ModelID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}


var ErrAmbiguousImageModel = errors.New("image model ID exists in multiple providers; provider_id is required")

// GetByModel resolves an enabled image-capable model to the provider credentials
// that own it. providerID is optional only when the model ID is unique.
func (r *ImageModelRepository) GetByModel(ctx context.Context, providerID int64, modelID string) (model.ImageModelConfig, error) {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return model.ImageModelConfig{}, errors.New("image model ID is required")
	}
	query := `
		SELECT p.id, p.name, p.base_url, p.api_key, pm.model_id, 1,
			COALESCE(NULLIF(c.timeout_seconds, 0), p.timeout_seconds), p.updated_at
		FROM ai_provider_model pm
		JOIN ai_provider p ON p.id=pm.provider_id
		JOIN ai_provider_model_capability cap
			ON cap.provider_id=pm.provider_id AND cap.model_id=pm.model_id
		LEFT JOIN ai_image_model_config c
			ON c.id=1 AND c.provider_id=p.id AND c.model_id=pm.model_id AND c.enabled=1
		WHERE pm.model_id=? AND pm.enabled=1 AND cap.supports_image=1
	`
	args := []any{modelID}
	if providerID > 0 {
		query += " AND p.id=?"
		args = append(args, providerID)
	}
	query += " ORDER BY p.id LIMIT 2"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return model.ImageModelConfig{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return model.ImageModelConfig{}, err
		}
		return model.ImageModelConfig{}, sql.ErrNoRows
	}
	var item model.ImageModelConfig
	var enabled int
	if err := rows.Scan(&item.ProviderID, &item.ProviderName, &item.BaseURL, &item.APIKey, &item.ModelID, &enabled, &item.TimeoutSeconds, &item.UpdatedAt); err != nil {
		return model.ImageModelConfig{}, err
	}
	item.Enabled = enabled == 1
	if providerID == 0 && rows.Next() {
		return model.ImageModelConfig{}, ErrAmbiguousImageModel
	}
	if err := rows.Err(); err != nil {
		return model.ImageModelConfig{}, err
	}
	return item, nil
}

func (r *ImageModelRepository) Active(ctx context.Context) (model.ImageModelConfig, error) {
	var item model.ImageModelConfig
	var enabled int
	err := r.db.QueryRowContext(ctx, `
		SELECT p.id, p.name, p.base_url, p.api_key, pm.model_id, c.enabled, c.timeout_seconds, c.updated_at
		FROM ai_image_model_config c
		JOIN ai_provider p ON p.id=c.provider_id
		JOIN ai_provider_model pm ON pm.provider_id=c.provider_id AND pm.model_id=c.model_id
		JOIN ai_provider_model_capability cap ON cap.provider_id=pm.provider_id AND cap.model_id=pm.model_id
		WHERE c.id=1 AND c.enabled=1 AND pm.enabled=1 AND cap.supports_image=1
	`).Scan(&item.ProviderID, &item.ProviderName, &item.BaseURL, &item.APIKey, &item.ModelID, &enabled, &item.TimeoutSeconds, &item.UpdatedAt)
	item.Enabled = enabled == 1
	return item, err
}

func (r *ImageModelRepository) Save(ctx context.Context, providerID int64, modelID string, enabled bool, timeoutSeconds int) error {
	modelID = strings.TrimSpace(modelID)
	if timeoutSeconds < 1 || timeoutSeconds > 3600 {
		return errors.New("图片生成超时必须在 1 到 3600 秒之间")
	}
	if providerID <= 0 || modelID == "" {
		if enabled {
			return errors.New("请选择一个已启用的图片模型")
		}
		_, err := r.db.ExecContext(ctx, "DELETE FROM ai_image_model_config WHERE id=1")
		return err
	}
	if enabled {
		var exists int
		err := r.db.QueryRowContext(ctx, `
			SELECT 1
			FROM ai_provider_model pm
			JOIN ai_provider_model_capability cap
				ON cap.provider_id=pm.provider_id AND cap.model_id=pm.model_id
			WHERE pm.provider_id=? AND pm.model_id=? AND pm.enabled=1 AND cap.supports_image=1
		`, providerID, modelID).Scan(&exists)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("所选模型尚未启用图片接口，请先在模型列表中标记为图片模型")
			}
			return err
		}
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ai_image_model_config (id, provider_id, model_id, enabled, timeout_seconds, updated_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			provider_id=excluded.provider_id,
			model_id=excluded.model_id,
			enabled=excluded.enabled,
			timeout_seconds=excluded.timeout_seconds,
			updated_at=excluded.updated_at
	`, providerID, modelID, boolInt(enabled), timeoutSeconds, time.Now())
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
