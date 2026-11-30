package model

import "time"

type ImageProvider struct {
	BaseURL        string
	APIKey         string
	Model          string
	Enabled        bool
	TimeoutSeconds int
	UpdatedAt      time.Time
}
