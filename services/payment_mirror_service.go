package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

var (
	ErrPlanNotFound                = errors.New("plan not found")
	ErrPaymentInitializationFailed = errors.New("failed to initialize payment")
	ErrPaymentGatewayNotConfigured = errors.New("payment gateway not configured")
	ErrGetPlansFailed              = errors.New("failed to get plans")
	ErrProcessWebhookFailed        = errors.New("failed to process webhook event")
)

func (s *MirrorService) InitiatePayment(ctx context.Context, userID, planID string) (*models.PaymentInitiationResponse, error) {
	// Fetch plan details from the database
	query := `SELECT pg_vendor, pg_plan_id FROM plans WHERE id = $1`
	var plan models.Plan
	plan.ID = planID
	err := s.db.QueryRowContext(ctx, query, planID).Scan(&plan.PGVendor, &plan.PGPlanID)
	if err != nil {
		slog.ErrorContext(ctx, "Error fetching plan details", slog.Any("error", err.Error()))
		return nil, ErrPlanNotFound
	}

	var (
		pgSubscriptionID string
	)

	query = `
		SELECT
			pg_subscription_id
		FROM
			subscriptions
		WHERE
			user_id = $1 AND plan_id = $2 AND pg_vendor = $3 AND status = $4
		ORDER BY
			created_at_utc DESC
		LIMIT 1
	`
	err = s.db.QueryRowContext(ctx, query, userID, plan.ID, plan.PGVendor, models.SubscriptionCreated).Scan(&pgSubscriptionID)

	if err == nil && pgSubscriptionID != "" {
		// reusing existing subscription
		slog.DebugContext(ctx, "Found existing subscription. Trying to reuse it.", slog.Any("user_id", userID), slog.Any("plan_id", plan.ID), slog.Any("pg_vendor", plan.PGVendor))
		switch plan.PGVendor {
		case models.PGVendorRazorpay:
			if res := s.verifyRazorpaySubscription(pgSubscriptionID); res != nil {
				return res, nil
			}
		default:
			slog.ErrorContext(ctx, "Unsupported payment gateway vendor during verification", slog.Any("vendor", plan.PGVendor))
			return nil, ErrPaymentGatewayNotConfigured
		}
	}

	var res *models.PaymentInitiationResponse

	switch plan.PGVendor {
	case models.PGVendorRazorpay:
		res, err = s.initiateRazorpayPayment(ctx, userID, &plan)
	default:
		slog.ErrorContext(ctx, "Unsupported payment gateway vendor", slog.Any("vendor", plan.PGVendor))
		res, err = nil, ErrPaymentGatewayNotConfigured
	}

	if err != nil {
		slog.ErrorContext(ctx, "Error initiating payment", slog.Any("error", err.Error()))
		return nil, ErrPaymentInitializationFailed
	}

	query = `INSERT INTO subscriptions (user_id, plan_id, pg_vendor, pg_subscription_id) VALUES ($1, $2, $3, $4)`

	_, err = s.db.ExecContext(ctx, query, userID, plan.ID, plan.PGVendor, res.PaymentRequestID)
	if err != nil {
		slog.ErrorContext(ctx, "Error recording order in database", slog.Any("error", err.Error()))
		return nil, ErrPaymentInitializationFailed
	}

	return res, nil
}

func (s *MirrorService) ProcessRazorpayEvent(ctx context.Context, eventID string, handler func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrProcessWebhookFailed
	}

	// lock on event_id
	res, err := tx.ExecContext(ctx, `INSERT INTO webhook_events (pg_event_id) VALUES ($1) ON CONFLICT DO NOTHING`, eventID)
	if err != nil {
		tx.Rollback()
		return ErrProcessWebhookFailed
	}

	rows, err := res.RowsAffected()
	if rows == 0 || err != nil {
		// error occured or duplicate event, ignore and rollback
		tx.Rollback()
		return nil
	}

	if err := handler(tx); err != nil {
		tx.Rollback()
		return err
	}

	return tx.Commit()
}

// Creates a transaction if tx is nil
func (s *MirrorService) UpdateSubscriptionStatus(ctx context.Context, subscriptionID string, status models.SubscriptionStatus, tx *sql.Tx) error {
	if tx == nil {
		tx, _ = s.db.BeginTx(ctx, nil)
		defer tx.Commit()
	}

	query := `UPDATE subscriptions
		SET status = CASE
			WHEN status = 'created' THEN $1::subscription_status
			WHEN status = 'authenticated' AND $1 IN ('activated', 'cancelled', 'failed') THEN $1::subscription_status
			WHEN status = 'activated' AND $1 IN ('paused', 'cancelled', 'completed', 'halted') THEN $1::subscription_status
			WHEN status = 'pending'   AND $1 IN ('activated', 'halted', 'cancelled', 'paused') THEN $1::subscription_status
			WHEN status = 'halted'    AND $1 IN ('activated', 'cancelled', 'paused') THEN $1::subscription_status
			WHEN status = 'paused'    AND $1 IN ('activated', 'cancelled', 'halted') THEN $1::subscription_status
			WHEN status = 'failed'    AND $1 IN ('activated', 'cancelled', 'halted') THEN $1::subscription_status
			ELSE status
		END,
		updated_at_utc = NOW()
		WHERE pg_subscription_id = $2`
	_, err := tx.ExecContext(ctx, query, status, subscriptionID)

	return err
}

func (s *MirrorService) ProcessSubscriptionActivated(ctx context.Context, event models.SubscriptionEvent, tx *sql.Tx) error {
	if tx == nil {
		tx, _ = s.db.BeginTx(ctx, nil)
		defer tx.Commit()
	}

	startDate := time.Unix(int64(event.StartDate), 0).UTC()
	endDate := time.Unix(int64(event.EndDate), 0).UTC()
	nextBillingAt := time.Unix(int64(event.NextChargeAt), 0).UTC()

	query := `UPDATE subscriptions 
		SET
			status = $1,
			start_date_utc = $2,
			end_date_utc = $3,
			next_billing_utc = $4,
			updated_at_utc = NOW()
		WHERE
		    pg_subscription_id = $5`
	_, err := tx.ExecContext(ctx, query, models.SubscriptionActivated, startDate, endDate, nextBillingAt, event.SubscriptionID)

	return err
}

func (s *MirrorService) ProcessSubscriptionCharged(ctx context.Context, subscriptionID string, payment models.PaymentEvent, tx *sql.Tx) error {
	if tx == nil {
		tx, _ = s.db.BeginTx(ctx, nil)
		defer tx.Commit()
	}

	query := `INSERT INTO payments
		(pg_payment_id, subscription_id, amount, currency, status, created_at_utc)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (pg_payment_id) DO NOTHING`
	_, err := tx.ExecContext(ctx, query, payment.ID, subscriptionID, payment.Amount, payment.Currency, payment.Status)
	return err
}

func (s *MirrorService) GetSubscriptionIDByPaymentGatewaySubscriptionID(ctx context.Context, pgSubscriptionID string, tx *sql.Tx) (string, error) {
	if tx == nil {
		tx, _ = s.db.BeginTx(ctx, nil)
		defer tx.Commit()
	}

	var subscriptionID string
	query := `SELECT id FROM subscriptions WHERE pg_subscription_id = $1`
	err := tx.QueryRowContext(ctx, query, pgSubscriptionID).Scan(&subscriptionID)
	if err != nil {
		return "", err
	}

	return subscriptionID, nil
}

// returns nil if subscription is not valid or not in 'created' status
func (s *MirrorService) verifyRazorpaySubscription(subscriptionID string) *models.PaymentInitiationResponse {
	razorpaySubscription, err := s.razorpay.Subscription.Fetch(subscriptionID, nil, nil)
	subscriptionStatus, ok := razorpaySubscription["status"].(string)
	shortURL, shortURLOk := razorpaySubscription["short_url"].(string)

	if ok && shortURLOk && err == nil && subscriptionStatus == "created" {
		return &models.PaymentInitiationResponse{
			PaymentRequestID: subscriptionID,
			PGVendor:         models.PGVendorRazorpay,
			PaymentURL:       shortURL,
		}
	}

	return nil
}

func (s *MirrorService) initiateRazorpayPayment(ctx context.Context, userID string, plan *models.Plan) (*models.PaymentInitiationResponse, error) {
	data := map[string]interface{}{
		"plan_id":         plan.PGPlanID,
		"total_count":     120, // 10 years
		"quantity":        1,
		"customer_notify": false,
		"notes": map[string]interface{}{
			"user_id": userID,
		},
	}

	res, err := s.razorpay.Subscription.Create(data, nil)
	if err != nil {
		slog.ErrorContext(ctx, "Error creating Razorpay subscription", slog.Any("error", err.Error()))
		return nil, ErrPaymentInitializationFailed
	}

	subID, ok := res["id"].(string)
	if !ok || subID == "" {
		slog.ErrorContext(ctx, "Invalid response from Razorpay", slog.Any("response", res))
		return nil, ErrPaymentInitializationFailed
	}

	paymentLink, ok := res["short_url"].(string)
	if !ok || paymentLink == "" {
		slog.ErrorContext(ctx, "Invalid payment link from Razorpay", slog.Any("response", res))
		// Even if short_url is not available, frontend can use the subscription ID to proceed.
	}

	return &models.PaymentInitiationResponse{
		PaymentRequestID: subID,
		PaymentURL:       paymentLink,
		PGVendor:         models.PGVendorRazorpay,
	}, nil
}

func (s *MirrorService) GetPlans(ctx context.Context) ([]models.Plan, error) {
	query := `SELECT
				id, COALESCE(pg_vendor, '') as pg_vendor, COALESCE(pg_plan_id, '') as pg_plan_id, label,
				price, currency, featured,
				features, is_popular, bandwidth_limit
			FROM 
				plans
			WHERE 
				featured = TRUE
			ORDER BY 
				price ASC`

	var plans = []models.Plan{}
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		slog.ErrorContext(ctx, "Error fetching plans from database", slog.Any("error", err.Error()))
		return nil, ErrGetPlansFailed
	}

	defer rows.Close()

	for rows.Next() {
		var plan models.Plan
		var featuresRaw []byte

		err := rows.Scan(
			&plan.ID,
			&plan.PGVendor,
			&plan.PGPlanID,
			&plan.Label,
			&plan.Price,
			&plan.Currency,
			&plan.Featured,
			&featuresRaw,
			&plan.IsPopular,
			&plan.BandwidthLimit,
		)
		if err != nil {
			slog.ErrorContext(ctx, "Error scanning plan row", slog.Any("error", err.Error()))
			return nil, ErrGetPlansFailed
		}

		if len(featuresRaw) > 0 {
			if err := json.Unmarshal(featuresRaw, &plan.Features); err != nil {
				slog.ErrorContext(ctx, "Error unmarshalling features", slog.Any("error", err.Error()))
				return nil, ErrGetPlansFailed
			}
		}

		plans = append(plans, plan)
	}

	if err = rows.Err(); err != nil {
		slog.ErrorContext(ctx, "Row iteration error", slog.Any("error", err.Error()))
		return nil, ErrGetPlansFailed
	}

	return plans, nil
}
