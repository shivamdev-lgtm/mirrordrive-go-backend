package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/lib/pq"
	"github.com/shivamdev-lgtm/go-mirror/infrastructure"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Service interface {
	// User related methods
	UpsertUser(context.Context, *models.Auth0User) (string, error)
	GetUserByID(context.Context, string) (*models.User, error)
	GetUserIDByAuth0ID(ctx context.Context, auth0ID string) (string, error)
	DeleteUserByAuth0ID(context.Context, string) error
	GetEmailByUserID(ctx context.Context, userID string) (string, error)
	GetEmailByAuth0ID(ctx context.Context, userID string) (string, error)

	// Task related methods
	InsertTask(ctx context.Context, status *models.Task) error
	GetTaskStatusByID(ctx context.Context, taskID string) (*models.Status, error)
	GetTasksByUserID(ctx context.Context, userID string, filters *models.GetAllMirrorsQueryParams) (*models.GetAllMirrorsResponse, error)
	UpdateTask(ctx context.Context, status *models.Status) error
	GetUploadIDByDownloadURL(ctx context.Context, url string) (string, error)
	MarkStaleTasksAsFailed(ctx context.Context) ([]string, error)

	// Torrent related methods
	SaveTorrentDetails(ctx context.Context, torrent *models.TorrentDetails, infoHash string) error
	GetTorrentDetails(ctx context.Context, infoHash string) (*models.TorrentDetails, error)

	// Payment related methods
	InitiatePayment(ctx context.Context, userID, planID string) (*models.PaymentInitiationResponse, error)
	GetPlans(ctx context.Context) ([]models.Plan, error)
	ProcessWebhookInTransaction(ctx context.Context, pgEventID string, handler func(*sql.Tx) error) error
	UpdateSubscriptionStatus(ctx context.Context, subscriptionID string, status models.SubscriptionStatus, tx *sql.Tx) error
	ProcessSubscriptionCharged(ctx context.Context, subscriptionID string, payment models.PaymentEvent, tx *sql.Tx) error
	ProcessSubscriptionActivated(ctx context.Context, event models.SubscriptionEvent, tx *sql.Tx) error
	GetSubscriptionIDByPaymentGatewaySubscriptionID(ctx context.Context, pgSubscriptionID string, tx *sql.Tx) (string, error)
}

type MirrorService struct {
	db                     *sql.DB
	paymentGatewayRegistry *infrastructure.PaymentGatewayRegistry
}

func NewMirrorService(db *sql.DB, paymentGatewayRegistry *infrastructure.PaymentGatewayRegistry) *MirrorService {
	return &MirrorService{db: db, paymentGatewayRegistry: paymentGatewayRegistry}
}

var (
	ErrUserUpsertFailed  = errors.New("failed to upsert user")
	ErrGetUserFailed     = errors.New("failed to get user by ID")
	ErrInsertTaskFailed  = errors.New("failed to insert task")
	ErrUpdateTaskFailed  = errors.New("failed to update task")
	ErrGetTaskFailed     = errors.New("failed to get task by ID")
	ErrGetUploadIDFailed = errors.New("failed to get upload ID by download URL")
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
		created_at, updated_at, picture,
		name, nickname, last_ip, last_login,
		logins_count, blocked, given_name, family_name
	FROM users WHERE user_id = $1 AND deleted <> TRUE;`

	user := &models.User{}
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&user.UserID, &user.ID, &user.Email, &user.EmailVerified, &user.Username, &user.PhoneNumber, &user.PhoneVerified,
		&user.CreatedAt, &user.UpdatedAt, &user.Picture,
		&user.Name, &user.Nickname, &user.LastIP, &user.LastLogin,
		&user.LoginsCount, &user.Blocked, &user.GivenName, &user.FamilyName,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		slog.ErrorContext(ctx, "Error getting user by ID", slog.Any("error", err.Error()))
		return nil, ErrGetUserFailed
	}

	return user, nil
}

func (s *MirrorService) GetUserByAuth0ID(ctx context.Context, auth0ID string) (*models.User, error) {
	query := `SELECT 
		user_id, auth0_id, email, email_verified, username, phone_number, phone_verified,
		created_at, updated_at, app_metadata, user_metadata, picture,
		name, nickname, multifactor, last_ip, last_login,
		logins_count, blocked, given_name, family_name
	FROM users WHERE auth0_id = $1 AND deleted <> TRUE;`

	user := &models.User{}
	var multifactor []sql.NullString
	err := s.db.QueryRowContext(ctx, query, auth0ID).Scan(
		&user.UserID, &user.ID, &user.Email, &user.EmailVerified, &user.Username, &user.PhoneNumber, &user.PhoneVerified,
		&user.CreatedAt, &user.UpdatedAt, &user.AppMetadata, &user.UserMetadata, &user.Picture,
		&user.Name, &user.Nickname, pq.Array(&multifactor), &user.LastIP, &user.LastLogin,
		&user.LoginsCount, &user.Blocked, &user.GivenName, &user.FamilyName,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		slog.ErrorContext(ctx, "Error getting user by ID", slog.Any("error", err.Error()))
		return nil, ErrGetUserFailed
	}

	for _, mf := range multifactor {
		if mf.Valid {
			user.Multifactor = append(user.Multifactor, mf.String)
		}
	}

	return user, nil
}

func (s *MirrorService) GetUserIDByAuth0ID(ctx context.Context, auth0ID string) (string, error) {
	query := `SELECT user_id FROM users WHERE auth0_id = $1 AND deleted <> TRUE;`

	var id string
	err := s.db.QueryRowContext(ctx, query, auth0ID).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}

		slog.ErrorContext(ctx, "Error getting user ID by Auth0 ID", slog.Any("error", err.Error()))
		return "", ErrGetUserFailed
	}

	return id, nil
}

func (s *MirrorService) GetEmailByUserID(ctx context.Context, userID string) (string, error) {
	query := `SELECT email FROM users WHERE user_id = $1 AND deleted <> TRUE;`

	var email string
	err := s.db.QueryRowContext(ctx, query, userID).Scan(&email)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}

		slog.ErrorContext(ctx, "Error getting email by user ID", slog.Any("error", err.Error()))
		return "", ErrGetUserFailed
	}

	return email, nil
}

func (s *MirrorService) GetEmailByAuth0ID(ctx context.Context, userID string) (string, error) {
	query := `SELECT email FROM users WHERE auth0_id = $1 AND deleted <> TRUE;`

	var email string
	err := s.db.QueryRowContext(ctx, query, userID).Scan(&email)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}

		slog.ErrorContext(ctx, "Error getting email by Auth0 ID", slog.Any("error", err.Error()))
		return "", ErrGetUserFailed
	}

	return email, nil
}

func (s *MirrorService) DeleteUserByAuth0ID(ctx context.Context, userID string) error {
	query := `UPDATE users SET deleted = TRUE WHERE auth0_id = $1;`
	_, err := s.db.ExecContext(ctx, query, userID)
	return err
}

func (s *MirrorService) InsertTask(ctx context.Context, task *models.Task) error {
	query := `
		INSERT INTO tasks (
			task_id,
			initiated_by_user_id,
			is_public,
			url,
			post_download_task,
			selected_files
		)
		VALUES (
			$1,
			$2,
			$3,
			$4,
			$5,
			$6
		);
	`

	if task.PostDownloadTask == "" {
		task.PostDownloadTask = models.PostDownloadNone
	}

	var (
		selectedFiles []byte = []byte("[]")
		err           error
	)

	if len(task.SelectedFiles) > 0 {
		selectedFiles, err = json.Marshal(task.SelectedFiles)
		if err != nil {
			slog.ErrorContext(ctx, "Error marshaling selected files", slog.Any("error", err.Error()))
			return ErrInsertTaskFailed
		}
	}

	if _, err := s.db.ExecContext(ctx, query, task.ID,
		task.UserID, false, task.URL, task.PostDownloadTask, selectedFiles,
	); err != nil {
		slog.ErrorContext(ctx, "Error inserting task", slog.Any("error", err.Error()))
		return ErrInsertTaskFailed
	}

	return nil
}

func (s *MirrorService) GetTaskStatusByID(ctx context.Context, taskID string) (*models.Status, error) {
	query := `
		SELECT 
			task_id,
			url,
			upload_url,
			COALESCE(download_id, '') AS download_id,
			COALESCE(upload_id, '') AS upload_id,
			initiated_by_user_id,
			COALESCE(name, '') AS name,
			COALESCE(path, '') AS path,
			status,
			is_public,
			COALESCE(size_in_bytes, 0) AS size_in_bytes,
			post_download_task,
			created_at_utc,
			COALESCE(updated_at_utc, created_at_utc) AS updated_at_utc
		FROM 
			tasks
		WHERE
			task_id = $1;
	`

	row := s.db.QueryRowContext(ctx, query, taskID)
	var status models.Status
	err := row.Scan(
		&status.TaskID, &status.URL, &status.UploadURL, &status.DownloadID, &status.UploadID, &status.InitiatedByUserID,
		&status.Name, &status.Path, &status.Status, &status.IsPublic,
		&status.SizeInBytes, &status.PostDownloadTask,
		&status.CreatedAtUTC, &status.UpdatedAtUTC,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		slog.ErrorContext(ctx, "Error getting task by ID", slog.Any("error", err.Error()))
		return nil, ErrGetTaskFailed
	}
	return &status, nil
}

func (s *MirrorService) GetTasksByUserID(ctx context.Context, userID string, filters *models.GetAllMirrorsQueryParams) (*models.GetAllMirrorsResponse, error) {
	query := `
		SELECT task_id,
			COALESCE(upload_id, '') AS upload_id,
			upload_url,
			COALESCE(name, '') AS name,
			status,
			is_public,
			COALESCE(size_in_bytes, 0) AS size_in_bytes,
			post_download_task,
			created_at_utc,
			COALESCE(updated_at_utc, created_at_utc) AS updated_at_utc
		FROM
			tasks
		WHERE
			initiated_by_user_id = $1
	`
	var statuses []models.TaskStatus
	if filters.Status != "" {
		for _, s := range strings.Split(filters.Status, ",") {
			statuses = append(statuses, models.TaskStatus(strings.TrimSpace(s)))
		}
	}

	if filters.Page == 0 {
		filters.Page = 1
	}

	if filters.Limit == 0 {
		filters.Limit = 10
	}

	args := []interface{}{userID, filters.Limit, (filters.Page - 1) * filters.Limit}

	// Add OR filter for statuses if provided
	if len(statuses) > 0 {
		query += ` AND status = ANY($4)`
		args = append(args, pq.Array(statuses))
	}

	// Add search query filter
	if filters.SearchQuery != "" {
		argIndex := 5
		if len(statuses) == 0 {
			argIndex = 4
		}

		query += fmt.Sprintf(` AND (name ILIKE $%d)`, argIndex)
		args = append(args, "%"+filters.SearchQuery+"%")
	}

	dir := strings.ToUpper(filters.Order) // Already validated by binding but just to be safe
	if dir != "ASC" && dir != "DESC" {
		dir = "DESC"
	}

	switch filters.OrderBy {
	// filters.Order is already sanitized to be either "asc" or "desc"
	case models.OrderByCreatedAtUTC:
		query += fmt.Sprintf(` ORDER BY created_at_utc %s, task_id`, dir)
	case models.OrderByUpdatedAtUTC:
		query += fmt.Sprintf(` ORDER BY updated_at_utc %s, task_id`, dir)
	case models.OrderByStatus:
		query += fmt.Sprintf(` ORDER BY status %s, task_id`, dir)
	case models.OrderByPostDownload:
		query += fmt.Sprintf(` ORDER BY post_download_task %s, task_id`, dir)
	case models.OrderByName:
		query += fmt.Sprintf(` ORDER BY name %s, task_id`, dir)
	case models.OrderBySize:
		query += fmt.Sprintf(` ORDER BY size_in_bytes %s, task_id`, dir)
	default:
		query += ` ORDER BY created_at_utc DESC`
	}

	query += ` LIMIT $2 OFFSET $3;`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting tasks by user ID", slog.Any("error", err.Error()))
		return nil, ErrGetTaskFailed
	}
	defer rows.Close()

	tasks := []*models.Status{}

	for rows.Next() {
		var s models.Status
		err := rows.Scan(
			&s.TaskID, &s.UploadID, &s.UploadURL,
			&s.Name, &s.Status, &s.IsPublic,
			&s.SizeInBytes, &s.PostDownloadTask,
			&s.CreatedAtUTC, &s.UpdatedAtUTC,
		)
		if err != nil {
			slog.ErrorContext(ctx, "Error scanning task row", slog.Any("error", err.Error()))
			return nil, ErrGetTaskFailed
		}
		tasks = append(tasks, &s)
	}
	if err = rows.Err(); err != nil {
		slog.ErrorContext(ctx, "Error iterating over task rows", slog.Any("error", err.Error()))
		return nil, ErrGetTaskFailed
	}

	var count uint

	query = `SELECT COUNT(*) as total_count FROM tasks WHERE initiated_by_user_id = $1`
	args = []interface{}{userID}
	// Add OR filter for statuses if provided
	if len(statuses) > 0 {
		query += ` AND status = ANY($2)`
		args = append(args, pq.Array(statuses))
	}

	// Add search query filter
	if filters.SearchQuery != "" {
		argIndex := 3
		if len(statuses) == 0 {
			argIndex = 2
		}

		query += fmt.Sprintf(` AND (name ILIKE $%d)`, argIndex)
		args = append(args, "%"+filters.SearchQuery+"%")
	}

	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		slog.ErrorContext(ctx, "Error getting total count of tasks", slog.Any("error", err.Error()))
		return nil, ErrGetTaskFailed
	}

	return &models.GetAllMirrorsResponse{
		Pagination: &models.Pagination{
			TotalCount: count,
			TotalPages: uint((count + filters.Limit - 1) / filters.Limit),
		},
		Mirrors: tasks,
	}, nil
}

func (s *MirrorService) UpdateTask(ctx context.Context, status *models.Status) error {
	query := `
		UPDATE tasks SET
			download_id = CASE WHEN $1 <> '' THEN $1 ELSE download_id END,
			name = CASE WHEN $2 <> '' THEN $2 ELSE name END,
    		path = CASE WHEN $3 <> '' THEN $3 ELSE path END,
			status = $4,
			size_in_bytes = $5,
			error_message = $6,
			upload_id = $7,
			upload_url = CASE WHEN $8 <> '' THEN $8 ELSE upload_url END,
			post_download_task = CASE WHEN $9 <> '' THEN $9::post_download_tasks ELSE post_download_task END,
			updated_at_utc = NOW()
		WHERE task_id = $10;
	`

	if _, err := s.db.ExecContext(ctx, query,
		status.DownloadID,
		status.Name,
		status.Path,
		status.Status,
		status.SizeInBytes,
		status.ErrorMessage,
		status.UploadID,
		status.UploadURL,
		status.PostDownloadTask,
		status.TaskID,
	); err != nil {
		slog.ErrorContext(ctx, "Error updating task", slog.Any("error", err.Error()))
		return ErrUpdateTaskFailed
	}

	return nil
}

func (s *MirrorService) GetUploadIDByDownloadURL(ctx context.Context, url string) (string, error) {
	query := `
		SELECT upload_id FROM tasks WHERE url_hash = uuid_generate_v5(uuid_ns_url(), $1) AND upload_id IS NOT NULL AND upload_id <> '' LIMIT 1;
	`
	var uploadID string
	err := s.db.QueryRowContext(ctx, query, url).Scan(&uploadID)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}

		slog.ErrorContext(ctx, "Error getting upload ID by download URL", slog.Any("error", err.Error()))
		return "", ErrGetUploadIDFailed
	}

	return uploadID, nil
}

func (s *MirrorService) MarkStaleTasksAsFailed(ctx context.Context) ([]string, error) {
	query := `
		UPDATE tasks
		SET status = 'failed',
			error_message = 'Server restarted during processing',
			updated_at_utc = NOW()
		WHERE status <> 'completed' AND status <> 'failed'
		RETURNING task_id;
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		slog.ErrorContext(ctx, "Error marking stale tasks as failed", slog.Any("error", err.Error()))
		return nil, err
	}

	defer rows.Close()

	var taskIDs []string
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			slog.ErrorContext(ctx, "Error scanning stale task ID", slog.Any("error", err.Error()))
			continue
		}

		taskIDs = append(taskIDs, taskID)
	}

	return taskIDs, nil
}

func (s *MirrorService) SaveTorrentDetails(ctx context.Context, torrent *models.TorrentDetails, infoHash string) error {
	query := `
		INSERT INTO torrent_details (info_hash, name, files)
		VALUES ($1, $2, $3)
		ON CONFLICT (info_hash) 
		DO UPDATE SET name = EXCLUDED.name, files = EXCLUDED.files;
	`

	filesJSON, err := json.Marshal(torrent.Info.Files)
	if err != nil {
		slog.ErrorContext(ctx, "Error marshaling torrent files to JSON", slog.Any("error", err.Error()))
		return err
	}

	_, err = s.db.ExecContext(ctx, query, strings.ToLower(infoHash), torrent.Info.Name, filesJSON)
	if err != nil {
		slog.ErrorContext(ctx, "Error saving torrent details", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (s *MirrorService) GetTorrentDetails(ctx context.Context, infoHash string) (*models.TorrentDetails, error) {
	query := `
		SELECT name, files
		FROM torrent_details
		WHERE info_hash = $1;
	`
	var name string
	var filesJSON []byte
	err := s.db.QueryRowContext(ctx, query, strings.ToLower(infoHash)).Scan(&name, &filesJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		slog.ErrorContext(ctx, "Error getting torrent details", slog.Any("error", err.Error()))
		return nil, err
	}

	var files []models.TorrentFile
	if err := json.Unmarshal(filesJSON, &files); err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling torrent files JSON", slog.Any("error", err.Error()))
		return nil, err
	}

	torrent := &models.TorrentDetails{
		Info: models.TorrentInfo{
			Name:  name,
			Files: files,
		},
	}

	return torrent, nil
}
