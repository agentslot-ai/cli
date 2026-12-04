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

//go:embed crypto-networks.json
var cryptoNetworksJSON []byte

// Plans describes seat pricing and billing periods.
type Plans struct {
	Currency string `json:"currency"`
	// BillingInterval is the period one seat unit pays for.
	BillingInterval             string `json:"billingInterval"`
	Seats                       []Seat `json:"seats"`
	FreeBridgeSlots             int    `json:"freeBridgeSlots"`
	BridgeBonusPerPro           int    `json:"bridgeBonusPerPro"`
	BridgeBonusPerBasic         int    `json:"bridgeBonusPerBasic"`
	GracePeriodHours            int    `json:"gracePeriodHours"`
	SuspensionDays              int    `json:"suspensionDays"`
	SupportResponseBusinessDays int    `json:"supportResponseBusinessDays"`
}

// Seat is one purchasable seat tier, sold in one-month units.
type Seat struct {
	Tier                string `json:"tier"`
	PriceMonthly        int    `json:"priceMonthly"` // whole units of Currency for one month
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

// CryptoNetworks lists the networks and tokens stablecoin checkouts accept.
type CryptoNetworks struct {
	// PayWindowMinutes is how long a stablecoin quote is shown as payable.
	PayWindowMinutes int             `json:"payWindowMinutes"`
	Networks         []CryptoNetwork `json:"networks"`
}

// CryptoNetwork is one blockchain network. Family selects the address format and the extended
// public key payment addresses are derived from: "evm" or "tron".
type CryptoNetwork struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Family        string `json:"family"`
	ChainID       int64  `json:"chainId,omitempty"`
	Confirmations int    `json:"confirmations"`
	// ExplorerAddressURL links to an address on a block explorer; {address} is replaced.
	ExplorerAddressURL string        `json:"explorerAddressUrl"`
	Assets             []CryptoAsset `json:"assets"`
}

// CryptoAsset is a dollar-pegged token accepted on a network.
type CryptoAsset struct {
	Symbol   string `json:"symbol"`
	Contract string `json:"contract"`
	Decimals int    `json:"decimals"`
}

// Network returns the network with id.
func (c CryptoNetworks) Network(id string) (CryptoNetwork, bool) {
	for _, n := range c.Networks {
		if n.ID == id {
			return n, true
		}
	}
	return CryptoNetwork{}, false
}

// Asset returns the token with symbol on the network.
func (n CryptoNetwork) Asset(symbol string) (CryptoAsset, bool) {
	for _, a := range n.Assets {
		if a.Symbol == symbol {
			return a, true
		}
	}
	return CryptoAsset{}, false
}

// LoadCryptoNetworks parses the embedded stablecoin network catalog.
func LoadCryptoNetworks() (CryptoNetworks, error) {
	var c CryptoNetworks
	if err := json.Unmarshal(cryptoNetworksJSON, &c); err != nil {
		return CryptoNetworks{}, fmt.Errorf("config: crypto-networks.json: %w", err)
	}
	if c.PayWindowMinutes <= 0 {
		return CryptoNetworks{}, fmt.Errorf("config: crypto-networks.json: payWindowMinutes must be positive")
	}
	seen := map[string]bool{}
	for _, n := range c.Networks {
		if n.ID == "" || seen[n.ID] || (n.Family != "evm" && n.Family != "tron") || len(n.Assets) == 0 || n.Confirmations < 0 {
			return CryptoNetworks{}, fmt.Errorf("config: crypto-networks.json: invalid network %q", n.ID)
		}
		seen[n.ID] = true
		for _, a := range n.Assets {
			if a.Symbol == "" || a.Contract == "" || a.Decimals < 2 || a.Decimals > 30 {
				return CryptoNetworks{}, fmt.Errorf("config: crypto-networks.json: invalid asset %q on %s", a.Symbol, n.ID)
			}
		}
	}
	return c, nil
}
