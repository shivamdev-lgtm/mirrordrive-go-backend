package infrastructure

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type PaymentGateway interface {
	// CreatePGRecord creates a payment gateway record for the given user and plan.
	CreatePGRecord(ctx context.Context, userID string, plan *models.Plan) (*models.PaymentInitiationResponse, error)
	// VerifyPGSubscription verifies the subscription status with the payment gateway is still valid to be reused.
	VerifyPGSubscription(ctx context.Context, subscriptionID string) *models.PaymentInitiationResponse
}
