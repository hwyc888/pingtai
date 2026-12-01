package model

import "time"

type ImageModelOption struct {
	ProviderID   int64
	ProviderName string
	ModelID      string
}

type ImageModelSelection struct {
	ProviderID int64
	ModelID    string
	Enabled    bool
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
