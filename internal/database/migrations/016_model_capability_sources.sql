CREATE TABLE IF NOT EXISTS ai_provider_model_capability_source (
  provider_id INTEGER NOT NULL,
  model_id TEXT NOT NULL,
  capability_source TEXT NOT NULL DEFAULT 'manual',
  updated_at DATETIME NOT NULL,
  PRIMARY KEY(provider_id, model_id)
);

-- Preserve explicit image/both selections made in earlier releases.
-- Plain chat selections may have been the old discovery default, so mark them
-- as legacy and let the new metadata-based discovery refresh them.
INSERT OR IGNORE INTO ai_provider_model_capability_source
  (provider_id, model_id, capability_source, updated_at)
SELECT
  provider_id,
  model_id,
  CASE WHEN supports_chat=1 AND supports_image=0 THEN 'legacy' ELSE 'manual' END,
  CURRENT_TIMESTAMP
FROM ai_provider_model_capability;
