package models

import "time"

type Auth0WebHookType string

const (
	Auth0WebHookTypeUserCreated Auth0WebHookType = "user.created"
	Auth0WebHookTypeUserUpdated Auth0WebHookType = "user.updated"
	Auth0WebHookTypeUserDeleted Auth0WebHookType = "user.deleted"
)

type Auth0UserWebhookRequest struct {
	Type Auth0WebHookType `json:"type" binding:"required"`
	Data struct {
		Object Auth0Object `json:"object" binding:"required"`
	} `json:"data" binding:"required"`
}

type Auth0Object struct {
	DeletedAt time.Time `json:"deleted_at"`
	Auth0User
}

type Auth0User struct {
	ID            string                 `json:"user_id"` // This is the Auth0 user ID.
	Email         string                 `json:"email" binding:"omitempty,email"`
	EmailVerified bool                   `json:"email_verified"`
	Username      string                 `json:"username"`
	PhoneNumber   string                 `json:"phone_number"`
	PhoneVerified bool                   `json:"phone_verified"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
	AppMetadata   map[string]interface{} `json:"app_metadata"`
	UserMetadata  map[string]interface{} `json:"user_metadata"`
	Picture       string                 `json:"picture"`
	Name          string                 `json:"name"`
	Nickname      string                 `json:"nickname"`
	Multifactor   []string               `json:"multifactor"`
	LastIP        string                 `json:"last_ip"`
	LastLogin     time.Time              `json:"last_login"`
	LoginsCount   int                    `json:"logins_count"`
	Blocked       bool                   `json:"blocked"`
	GivenName     string                 `json:"given_name"`
	FamilyName    string                 `json:"family_name"`
}

type User struct {
	Auth0User
	UserID string `json:"user_id"` // This is the internal user ID.
}
