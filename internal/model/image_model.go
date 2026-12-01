package model

import "time"

type ImageModelOption struct {
	ProviderID   int64  `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	ModelID      string `json:"model_id"`
}

type ImageModelSelection struct {
	ProviderID     int64
	ModelID        string
	Enabled        bool
	TimeoutSeconds int
}

type ImageModelConfig struct {
	ProviderID      int64
	ProviderName    string
	BaseURL         string
	APIKey          string
	ModelID         string
	Enabled         bool
	TimeoutSeconds  int
	UpdatedAt       time.Time
}
