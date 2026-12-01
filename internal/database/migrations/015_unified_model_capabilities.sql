CREATE TABLE IF NOT EXISTS ai_provider_model_capability (
  provider_id INTEGER NOT NULL,
  model_id TEXT NOT NULL,
  supports_chat INTEGER NOT NULL DEFAULT 1,
  supports_image INTEGER NOT NULL DEFAULT 0,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY(provider_id, model_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_provider_model_capability_image
  ON ai_provider_model_capability(supports_image, provider_id, model_id);

INSERT OR IGNORE INTO ai_provider_model_capability
  (provider_id, model_id, supports_chat, supports_image, updated_at)
SELECT provider_id, model_id, 1, 0, CURRENT_TIMESTAMP
FROM ai_provider_model;

CREATE TABLE IF NOT EXISTS ai_image_model_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  provider_id INTEGER NOT NULL,
  model_id TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 0,
  timeout_seconds INTEGER NOT NULL DEFAULT 300,
  updated_at DATETIME NOT NULL,
  FOREIGN KEY(provider_id) REFERENCES ai_provider(id) ON DELETE CASCADE
);

-- Move the former standalone image provider into the existing shared provider list.
INSERT OR IGNORE INTO ai_provider
  (name, base_url, api_key, protocol, active, default_model, max_output_tokens, timeout_seconds, system_prompt, created_at, updated_at)
SELECT
  '图片模型迁移-' || old.id, old.base_url, old.api_key, 'openai', 0, '', 0,
  CASE WHEN old.timeout_seconds > 0 THEN old.timeout_seconds ELSE 300 END, '',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM ai_image_provider old
WHERE old.id = 1 AND old.base_url <> '' AND old.model <> ''
  AND NOT EXISTS (
    SELECT 1 FROM ai_provider p WHERE p.base_url = old.base_url AND p.api_key = old.api_key
  );

INSERT INTO ai_provider_model
  (provider_id, model_id, context_length, max_output_tokens, enabled, discovered_at)
SELECT p.id, old.model, NULL, NULL, 1, CURRENT_TIMESTAMP
FROM ai_image_provider old
JOIN ai_provider p ON p.base_url = old.base_url AND p.api_key = old.api_key
WHERE old.id = 1 AND old.model <> ''
ON CONFLICT(provider_id, model_id) DO UPDATE SET enabled = 1;

INSERT INTO ai_provider_model_capability
  (provider_id, model_id, supports_chat, supports_image, updated_at)
SELECT p.id, old.model, 0, 1, CURRENT_TIMESTAMP
FROM ai_image_provider old
JOIN ai_provider p ON p.base_url = old.base_url AND p.api_key = old.api_key
WHERE old.id = 1 AND old.model <> ''
ON CONFLICT(provider_id, model_id) DO UPDATE SET
  supports_image = 1,
  updated_at = CURRENT_TIMESTAMP;

INSERT OR IGNORE INTO ai_image_model_config
  (id, provider_id, model_id, enabled, timeout_seconds, updated_at)
SELECT 1, p.id, old.model, old.enabled,
  CASE WHEN old.timeout_seconds > 0 THEN old.timeout_seconds ELSE 300 END, CURRENT_TIMESTAMP
FROM ai_image_provider old
JOIN ai_provider p ON p.base_url = old.base_url AND p.api_key = old.api_key
WHERE old.id = 1 AND old.model <> '';

-- Clear the legacy source only after its credentials and model have been imported.
-- This prevents deleted shared-provider records from being resurrected on later startups.
UPDATE ai_image_provider
SET base_url = '', api_key = '', model = '', enabled = 0
WHERE id = 1 AND EXISTS (
  SELECT 1
  FROM ai_provider p
  JOIN ai_provider_model pm ON pm.provider_id = p.id AND pm.model_id = ai_image_provider.model
  JOIN ai_provider_model_capability cap ON cap.provider_id = pm.provider_id AND cap.model_id = pm.model_id
  WHERE p.base_url = ai_image_provider.base_url
    AND p.api_key = ai_image_provider.api_key
    AND cap.supports_image = 1
);
