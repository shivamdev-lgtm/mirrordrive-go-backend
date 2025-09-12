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

type PaymentStatus string

const (
	SubscriptionCreated   PaymentStatus = "created"
	SubscriptionPending   PaymentStatus = "pending"
	SubscriptionCompleted PaymentStatus = "completed"
	SubscriptionFailed    PaymentStatus = "failed"
	SubscriptionCancelled PaymentStatus = "cancelled"
	SubscriptionRefunded  PaymentStatus = "refunded"
)
