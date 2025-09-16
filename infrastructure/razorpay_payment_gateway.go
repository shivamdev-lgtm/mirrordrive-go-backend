package infrastructure

import (
	"context"
	"errors"
	"log/slog"

	"github.com/razorpay/razorpay-go"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

var (
	ErrPaymentInitializationFailed = errors.New("failed to initialize payment")
)

type RazorpayPaymentGateway struct {
	client *razorpay.Client
}

func NewRazorpayPaymentGateway(apiKey, apiSecret string) *RazorpayPaymentGateway {
	client := razorpay.NewClient(apiKey, apiSecret)
	return &RazorpayPaymentGateway{
		client: client,
	}
}

func (r *RazorpayPaymentGateway) CreatePGRecord(ctx context.Context, userID string, plan *models.Plan) (*models.PaymentInitiationResponse, error) {
	data := map[string]interface{}{
		"plan_id":         plan.PGPlanID,
		"total_count":     120, // 10 years
		"quantity":        1,
		"customer_notify": false,
		"notes": map[string]interface{}{
			"user_id": userID,
		},
	}

	res, err := r.client.Subscription.Create(data, nil)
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

func (r *RazorpayPaymentGateway) VerifyPGSubscription(ctx context.Context, subscriptionID string) *models.PaymentInitiationResponse {
	razorpaySubscription, err := r.client.Subscription.Fetch(subscriptionID, nil, nil)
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
