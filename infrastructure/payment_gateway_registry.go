package infrastructure

import (
	"fmt"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Matcher func(gateway models.PaymentGatewayVendor) bool

type Registry interface {
	Register(Matcher, PaymentGateway)
	GetPaymentGateway(models.PaymentGatewayVendor) (PaymentGateway, error)
}

type PaymentGatewayRegistry struct {
	entries []struct {
		matcher        Matcher
		paymentGateway PaymentGateway
	}
}

func NewPaymentGatewayRegistry() *PaymentGatewayRegistry {
	return &PaymentGatewayRegistry{}
}

func (r *PaymentGatewayRegistry) Register(matcher Matcher, d PaymentGateway) {
	r.entries = append(r.entries, struct {
		matcher        Matcher
		paymentGateway PaymentGateway
	}{matcher, d})
}

// This method finds a suitable payment gateway for the given vendor using the registered matchers.
// If a match is found, it stores the instance in a map with the task ID as the key
// for future retrieval and returns the gateway client. If no match is found, it returns an error.
func (r *PaymentGatewayRegistry) GetPaymentGateway(vendor models.PaymentGatewayVendor) (PaymentGateway, error) {
	for _, entry := range r.entries {
		if entry.matcher(vendor) {
			return entry.paymentGateway, nil
		}
	}
	return nil, fmt.Errorf("no suitable payment gateway found for vendor %s", vendor)
}
