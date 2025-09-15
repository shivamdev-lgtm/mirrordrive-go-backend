package models

type RazorpayEvent string

const (
	RazorpayEventSubscriptionCreated       RazorpayEvent = "subscription.created"
	RazorpayEventSubscriptionAuthenticated RazorpayEvent = "subscription.authenticated"
	RazorpayEventSubscriptionActivated     RazorpayEvent = "subscription.activated"
	RazorpayEventSubscriptionCharged       RazorpayEvent = "subscription.charged"
	RazorpayEventSubscriptionCompleted     RazorpayEvent = "subscription.completed"

	RazorpayEventSubscriptionPending   RazorpayEvent = "subscription.pending"
	RazorpayEventSubscriptionPaused    RazorpayEvent = "subscription.paused"
	RazorpayEventSubscriptionResumed   RazorpayEvent = "subscription.resumed"
	RazorpayEventSubscriptionCancelled RazorpayEvent = "subscription.cancelled"
	RazorpayEventSubscriptionHalted    RazorpayEvent = "subscription.halted"

	RazorpayEventPaymentRefunded RazorpayEvent = "payment.refunded"
)

// RazorpayWebhook represents the webhook structure sent by Razorpay
type RazorpayWebhook struct {
	Entity    string          `json:"entity"`
	AccountID string          `json:"account_id"`
	Event     RazorpayEvent   `json:"event"`
	Contains  []string        `json:"contains"`
	Payload   RazorpayPayload `json:"payload"`
	CreatedAt int64           `json:"created_at"`
}

// RazorpayPayload holds different possible entities Razorpay may send
type RazorpayPayload struct {
	Payment      *RazorpayPayment      `json:"payment,omitempty"`
	Subscription *RazorpaySubscription `json:"subscription,omitempty"`
	Order        *RazorpayOrder        `json:"order,omitempty"`
	Plan         *RazorpayPlan         `json:"plan,omitempty"`
	// Add more entities as needed
}

// RazorpayPayment represents a payment entity
type RazorpayPayment struct {
	Entity RazorpayPaymentEntity `json:"entity"`
}

type RazorpayPaymentEntity struct {
	ID            string   `json:"id"`
	Entity        string   `json:"entity"`
	Amount        int64    `json:"amount"`
	Currency      Currency `json:"currency"`
	Status        string   `json:"status"`
	OrderID       string   `json:"order_id"`
	InvoiceID     string   `json:"invoice_id"`
	International bool     `json:"international"`
	Method        string   `json:"method"`
	Email         string   `json:"email"`
	Contact       string   `json:"contact"`
	// Add more fields as per Razorpay docs
}

// RazorpaySubscription represents a subscription entity
type RazorpaySubscription struct {
	Entity RazorpaySubscriptionEntity `json:"entity"`
}

type RazorpaySubscriptionEntity struct {
	ID           string            `json:"id"`
	Entity       string            `json:"entity"`
	PlanID       string            `json:"plan_id"`
	CustomerID   string            `json:"customer_id"`
	Status       string            `json:"status"`
	CurrentStart int64             `json:"current_start"`
	StartAt      int64             `json:"start_at"`
	CurrentEnd   int64             `json:"current_end"`
	ChargeAt     int64             `json:"charge_at"`
	EndAt        int64             `json:"end_at"`
	EndedAt      int64             `json:"ended_at"`
	Quantity     int64             `json:"quantity"`
	Notes        map[string]string `json:"notes"`
	// Add more fields as needed
}

// RazorpayOrder represents an order entity
type RazorpayOrder struct {
	Entity RazorpayOrderEntity `json:"entity"`
}

type RazorpayOrderEntity struct {
	ID       string `json:"id"`
	Entity   string `json:"entity"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
	// Add more fields if necessary
}

// RazorpayPlan represents a plan entity
type RazorpayPlan struct {
	Entity RazorpayPlanEntity `json:"entity"`
}

type RazorpayPlanEntity struct {
	ID       string `json:"id"`
	Entity   string `json:"entity"`
	Interval int    `json:"interval"`
	Period   string `json:"period"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}
