package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func verifyRazorpaySignature(body []byte, receivedSignature, secret string) bool {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	expectedSignature := hex.EncodeToString(h.Sum(nil))

	return hmac.Equal([]byte(receivedSignature), []byte(expectedSignature))
}

func (h *RequestHandler) RazorpayWebhookHandler(c *gin.Context) {
	// Read raw body
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unable to read request body"})
		return
	}

	signature := c.GetHeader("X-Razorpay-Signature")
	if signature == "" {
		slog.ErrorContext(c, "Missing Razorpay signature header")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "You are not that smart bruh!"})
		return
	}

	if !verifyRazorpaySignature(body, signature, h.razorPayWebhookSecret) {
		slog.ErrorContext(c, "Invalid Razorpay signature", slog.Any("received_signature", signature))
		c.JSON(http.StatusUnauthorized, gin.H{"error": "You are not that smart bruh!"})
		return
	}

	// At this point, the webhook is verified and we can process the payload
	var payload models.RazorpayWebhook
	if err := json.Unmarshal(body, &payload); err != nil {
		slog.ErrorContext(c, "Error unmarshaling webhook payload", slog.Any("error", err.Error()))
		c.Status(http.StatusBadRequest)
		return
	}

	eventID := c.GetHeader("x-razorpay-event-id")
	if eventID == "" {
		slog.ErrorContext(c, "Missing Razorpay event ID header")
		c.Status(http.StatusBadRequest)
		return
	}

	err = h.dbService.ProcessWebhookInTransaction(c, eventID, func(tx *sql.Tx) error {
		switch payload.Event {
		case models.RazorpayEventSubscriptionAuthenticated:
			slog.InfoContext(c, "Razorpay subscription authenticated event received")
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionAuthorized, tx)

		case models.RazorpayEventSubscriptionActivated:
			slog.InfoContext(c, "Razorpay subscription activated event received")
			return h.dbService.ProcessSubscriptionActivated(c, models.SubscriptionEvent{
				SubscriptionID: payload.Payload.Subscription.Entity.ID,
				PaymentID:      payload.Payload.Payment.Entity.ID,
				StartDate:      payload.Payload.Subscription.Entity.StartAt,
				EndDate:        payload.Payload.Subscription.Entity.EndAt,
				NextChargeAt:   payload.Payload.Subscription.Entity.CurrentEnd,
			}, tx)

		case models.RazorpayEventSubscriptionCharged:
			slog.InfoContext(c, "Razorpay subscription charged event received")

			subscriptionID, err := h.dbService.GetSubscriptionIDByPaymentGatewaySubscriptionID(c, payload.Payload.Subscription.Entity.ID, tx)
			if err != nil {
				slog.ErrorContext(c, "Error fetching subscription by PG subscription ID", slog.Any("error", err.Error()), slog.Any("pg_subscription_id", payload.Payload.Subscription.Entity.ID))
				return err
			}
			if subscriptionID == "" {
				slog.ErrorContext(c, "No subscription found for PG subscription ID", slog.Any("pg_subscription_id", payload.Payload.Subscription.Entity.ID))
				return errors.New("no subscription found for PG subscription ID")
			}

			return h.dbService.ProcessSubscriptionCharged(c, subscriptionID, models.PaymentEvent{
				ID:            payload.Payload.Payment.Entity.ID,
				Amount:        payload.Payload.Payment.Entity.Amount,
				Currency:      payload.Payload.Payment.Entity.Currency,
				Status:        models.PaymentStatusCharged,
				OrderID:       payload.Payload.Payment.Entity.OrderID,
				InvoiceID:     payload.Payload.Payment.Entity.InvoiceID,
				International: payload.Payload.Payment.Entity.International,
				Method:        payload.Payload.Payment.Entity.Method,
			}, tx)
		case models.RazorpayEventSubscriptionCompleted:
			slog.InfoContext(c, "Razorpay subscription completed event received", slog.Any("payload", payload.Payload))
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionCompleted, tx)
		case models.RazorpayEventSubscriptionCancelled:
			slog.InfoContext(c, "Razorpay subscription cancelled event received", slog.Any("payload", payload.Payload))
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionCancelled, tx)
		case models.RazorpayEventPaymentRefunded:
			slog.InfoContext(c, "Razorpay payment refunded event received", slog.Any("payload", payload.Payload))

		case models.RazorpayEventSubscriptionPaused:
			slog.InfoContext(c, "Razorpay subscription paused event received", slog.Any("payload", payload.Payload))
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionPaused, tx)
		case models.RazorpayEventSubscriptionResumed:
			slog.InfoContext(c, "Razorpay subscription resumed event received", slog.Any("payload", payload.Payload))
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionActivated, tx)
		case models.RazorpayEventSubscriptionHalted:
			slog.InfoContext(c, "Razorpay subscription halted event received", slog.Any("payload", payload.Payload))
			return h.dbService.UpdateSubscriptionStatus(c, payload.Payload.Subscription.Entity.ID, models.SubscriptionHalted, tx)
		default:
			slog.WarnContext(c, "Unhandled Razorpay event type", slog.Any("event", payload.Event))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Unhandled event type"})
			return errors.New("unhandled event type")
		}

		return nil
	})
	if err != nil {
		slog.ErrorContext(c, "Error checking/marking webhook event", slog.Any("error", err.Error()), slog.Any("event_id", eventID))
		c.Status(http.StatusInternalServerError)
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "Webhook processed"})
}
