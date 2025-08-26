package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/lib/pq"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Service interface {
	UpsertUser(context.Context, *models.Auth0User) (string, error)
	GetUserByID(context.Context, string) (*models.User, error)
	DeleteUserByAuth0ID(string) error
}

type MirrorService struct {
	db *sql.DB
}

func NewMirrorService(db *sql.DB) *MirrorService {
	return &MirrorService{db: db}
}

var (
	ErrUserUpsertFailed = errors.New("failed to upsert user")
	ErrGetUserFailed    = errors.New("failed to get user by ID")
)

func (s *MirrorService) UpsertUser(ctx context.Context, user *models.Auth0User) (string, error) {
	query := `INSERT INTO users (
		auth0_id, email, email_verified, username, phone_number, phone_verified,
		created_at, updated_at, app_metadata, user_metadata, picture,
		name, nickname, multifactor, last_ip, last_login,
		logins_count, blocked, given_name, family_name
	)
	VALUES (
		$1, $2, $3, $4, $5, $6,
		$7, $8, $9, $10, $11,
		$12, $13, $14, $15, $16,
		$17, $18, $19, $20
	)
	ON CONFLICT (auth0_id) DO UPDATE SET
		email = EXCLUDED.email,
		email_verified = EXCLUDED.email_verified,
		username = EXCLUDED.username,
		phone_number = EXCLUDED.phone_number,
		phone_verified = EXCLUDED.phone_verified,
		updated_at = EXCLUDED.updated_at,
		app_metadata = EXCLUDED.app_metadata,
		user_metadata = EXCLUDED.user_metadata,
		picture = EXCLUDED.picture,
		name = EXCLUDED.name,
		nickname = EXCLUDED.nickname,
		multifactor = EXCLUDED.multifactor,
		last_ip = EXCLUDED.last_ip,
		last_login = EXCLUDED.last_login,
		logins_count = EXCLUDED.logins_count,
		blocked = EXCLUDED.blocked,
		given_name = EXCLUDED.given_name,
		family_name = EXCLUDED.family_name,
		deleted = FALSE
	RETURNING user_id;
	`
	appMeta, _ := json.Marshal(user.AppMetadata)
	userMeta, _ := json.Marshal(user.UserMetadata)
	multifactor, _ := json.Marshal(user.Multifactor)

	var id string
	err := s.db.QueryRowContext(ctx, query,
		user.ID, user.Email, user.EmailVerified, user.Username, user.PhoneNumber, user.PhoneVerified,
		user.CreatedAt, user.UpdatedAt, appMeta, userMeta, user.Picture,
		user.Name, user.Nickname, multifactor, user.LastIP, user.LastLogin,
		user.LoginsCount, user.Blocked, user.GivenName, user.FamilyName,
	).Scan(&id)

	if err != nil {
		slog.ErrorContext(ctx, "Error upserting user", slog.Any("error", err.Error()))
		return "", ErrUserUpsertFailed
	}
	return id, nil
}

func (s *MirrorService) GetUserByID(ctx context.Context, id string) (*models.User, error) {
	query := `SELECT 
		user_id, auth0_id, email, email_verified, username, phone_number, phone_verified,
		created_at, updated_at, app_metadata, user_metadata, picture,
		name, nickname, multifactor, last_ip, last_login,
		logins_count, blocked, given_name, family_name
	FROM users WHERE user_id = $1 AND deleted <> TRUE;`

	user := &models.User{}
	var multifactor []sql.NullString
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&user.UserID, &user.ID, &user.Email, &user.EmailVerified, &user.Username, &user.PhoneNumber, &user.PhoneVerified,
		&user.CreatedAt, &user.UpdatedAt, &user.AppMetadata, &user.UserMetadata, &user.Picture,
		&user.Name, &user.Nickname, pq.Array(&multifactor), &user.LastIP, &user.LastLogin,
		&user.LoginsCount, &user.Blocked, &user.GivenName, &user.FamilyName,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, ErrGetUserFailed
	}

	for _, mf := range multifactor {
		if mf.Valid {
			user.Multifactor = append(user.Multifactor, mf.String)
		}
	}

	return user, nil
}

func (s *MirrorService) DeleteUserByAuth0ID(userID string) error {
	query := `UPDATE users SET deleted = TRUE WHERE auth0_id = $1;`
	_, err := s.db.Exec(query, userID)
	return err
}
