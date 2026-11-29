// Package config exposes product facts shared by the Go services and the website: seat pricing,
// billing periods and the gateway error catalog. The JSON files in this directory are the single
// source; the website reads the same files at build time.
package config

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed plans.json
var plansJSON []byte

//go:embed gateway-errors.json
var gatewayErrorsJSON []byte

// Plans describes seat pricing and billing periods.
type Plans struct {
	Currency                    string `json:"currency"`
	BillingInterval             string `json:"billingInterval"`
	Seats                       []Seat `json:"seats"`
	FreeBridgeSlots             int    `json:"freeBridgeSlots"`
	BridgeBonusPerPro           int    `json:"bridgeBonusPerPro"`
	BridgeBonusPerBasic         int    `json:"bridgeBonusPerBasic"`
	GracePeriodHours            int    `json:"gracePeriodHours"`
	SuspensionDays              int    `json:"suspensionDays"`
	EgressCooldownHours         int    `json:"egressCooldownHours"`
	SupportResponseBusinessDays int    `json:"supportResponseBusinessDays"`
}

// Seat is one purchasable seat tier.
type Seat struct {
	Tier                string `json:"tier"`
	PriceMonthly        int    `json:"priceMonthly"` // whole units of Currency
	CheckoutProductName string `json:"checkoutProductName"`
}

// Seat returns the seat definition for a tier.
func (p Plans) Seat(tier string) (Seat, bool) {
	for _, s := range p.Seats {
		if s.Tier == tier {
			return s, true
		}
	}
	return Seat{}, false
}

// LocalizedText holds English and Chinese variants of a sentence.
type LocalizedText struct {
	EN string `json:"en"`
	ZH string `json:"zh"`
}

// GatewayError is a platform-generated gateway error documented on the troubleshooting page.
type GatewayError struct {
	Type    string        `json:"type"`
	Status  int           `json:"status"`
	Summary LocalizedText `json:"summary"`
	Action  LocalizedText `json:"action"`
}

// LoadPlans parses the embedded pricing definition.
func LoadPlans() (Plans, error) {
	var p Plans
	if err := json.Unmarshal(plansJSON, &p); err != nil {
		return Plans{}, fmt.Errorf("config: plans.json: %w", err)
	}
	return p, nil
}

// LoadGatewayErrors parses the embedded gateway error catalog.
func LoadGatewayErrors() ([]GatewayError, error) {
	var errs []GatewayError
	if err := json.Unmarshal(gatewayErrorsJSON, &errs); err != nil {
		return nil, fmt.Errorf("config: gateway-errors.json: %w", err)
	}
	return errs, nil
}
