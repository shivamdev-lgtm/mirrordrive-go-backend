package models

type PaymentGatewayVendor string

const (
	PGVendorRazorpay     PaymentGatewayVendor = "razorpay"
	PGVendorStripe       PaymentGatewayVendor = "stripe"
	PGVendorDodoPayments PaymentGatewayVendor = "dodo"
)

type Currency string

const (
	CurrencyINR Currency = "INR"
	CurrencyUSD Currency = "USD"
	CurrencyEUR Currency = "EUR"
)

type Plan struct {
	ID             string               `json:"id"`
	Label          string               `json:"label"`
	Price          int                  `json:"price"` // In the smallest currency unit.
	Currency       string               `json:"currency"`
	BandwidthLimit int                  `json:"bandwidth_limit"` // In GB.
	PGVendor       PaymentGatewayVendor `json:"pg_vendor"`       // Payment Gateway Vendor
	PGPlanID       string               `json:"pg_plan_id"`
	Featured       bool                 `json:"featured"` // Should be displayed on the pricing page.
	Features       []string             `json:"features"`
	IsPopular      bool                 `json:"is_popular"`
}

type PaymentInitiationResponse struct {
	PaymentRequestID string               `json:"payment_request_id"`
	PaymentURL       string               `json:"payment_url"`
	PGVendor         PaymentGatewayVendor `json:"pg_vendor"`
}

type SubscriptionStatus string

const (
	SubscriptionCreated    SubscriptionStatus = "created"       // Subscription has been created but not yet authorized by the user.
	SubscriptionAuthorized SubscriptionStatus = "authenticated" // The subscription has been authorized by the user but not yet activated.
	SubscriptionActivated  SubscriptionStatus = "activated"     // The subscription is active and the user has been charged the first time. Only this state is considered as active subscription.
	SubscriptionCompleted  SubscriptionStatus = "completed"     // The billing cycle has been completed. Further charges on this subscription is not possible.
	SubscriptionPending    SubscriptionStatus = "pending"       // The subscription is pending, usually due to payment issues.
	SubscriptionFailed     SubscriptionStatus = "failed"        // The subscription has failed due to payment issues.
	SubscriptionCancelled  SubscriptionStatus = "cancelled"     // The subscription has been cancelled by the user or admin.
	SubscriptionPaused     SubscriptionStatus = "paused"        // The subscription has been paused by the user or admin.
	SubscriptionHalted     SubscriptionStatus = "halted"        // The subscription has been halted because of non payment.
)

type SubscriptionEvent struct {
	SubscriptionID string `json:"subscription_id"`
	PaymentID      string `json:"payment_id"`
	StartDate      int64  `json:"start_date"` // When this event happened.
	EndDate        int64  `json:"end_date"`
	NextChargeAt   int64  `json:"next_charge_at"`
}

type PaymentStatus string

const (
	PaymentStatusCreated         PaymentStatus = "created"
	PaymentStatusCharged         PaymentStatus = "charged"
	PaymentStatusFailed          PaymentStatus = "failed"
	PaymentStatusRefundCreated   PaymentStatus = "refund_created"
	PaymentStatusRefundCompleted PaymentStatus = "refund_completed"
	PaymentStatusRefundFailed    PaymentStatus = "refund_failed"
)

type PaymentEvent struct {
	ID            string        `json:"id"`
	OrderID       string        `json:"order_id"`
	InvoiceID     string        `json:"invoice_id"`
	Amount        int64         `json:"amount"`
	Currency      Currency      `json:"currency"`
	International bool          `json:"international"`
	Method        string        `json:"method"`
	Status        PaymentStatus `json:"status"`
}
