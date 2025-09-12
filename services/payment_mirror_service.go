package services

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

var (
	ErrPlanNotFound                = errors.New("plan not found")
	ErrPaymentInitializationFailed = errors.New("unsupported payment gateway vendor")
	ErrPaymentGatewayNotConfigured = errors.New("payment gateway not configured")
	ErrGetPlansFailed              = errors.New("failed to get plans")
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
			pg_order_id
		FROM 
			orders 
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

	query = `INSERT INTO orders (user_id, plan_id, pg_vendor, pg_order_id, status) VALUES ($1, $2, $3, $4, $5)`

	_, err = s.db.ExecContext(ctx, query, userID, plan.ID, plan.PGVendor, res.PaymentRequestID, models.SubscriptionCreated)
	if err != nil {
		slog.ErrorContext(ctx, "Error recording order in database", slog.Any("error", err.Error()))
		return nil, ErrPaymentInitializationFailed
	}

	return res, nil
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
		"total_count":     1,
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
				id, pg_vendor, pg_plan_id, label,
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
