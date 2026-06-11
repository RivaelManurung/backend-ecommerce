package domain

import (
	"context"
	"time"
)

// Socials holds optional social profile links.
type Socials struct {
	Instagram string `json:"instagram" bson:"instagram"`
	Facebook  string `json:"facebook" bson:"facebook"`
	Tiktok    string `json:"tiktok" bson:"tiktok"`
}

// Setting is a singleton company profile document.
type Setting struct {
	ID          string    `json:"id" bson:"_id"`
	CompanyName string    `json:"companyName" bson:"companyName"`
	Tagline     string    `json:"tagline" bson:"tagline"`
	Email       string    `json:"email" bson:"email"`
	Phone       string    `json:"phone" bson:"phone"`
	WhatsApp    string    `json:"whatsapp" bson:"whatsapp"`
	Address     string    `json:"address" bson:"address"`
	LogoURL     string    `json:"logoUrl" bson:"logoUrl"`
	Socials     Socials   `json:"socials" bson:"socials"`
	UpdatedAt   time.Time `json:"updatedAt" bson:"updatedAt"`
}

type SettingRepository interface {
	Get(ctx context.Context) (*Setting, error)
	Upsert(ctx context.Context, s *Setting) error
}
