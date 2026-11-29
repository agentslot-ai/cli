package config

import (
	"net/http"
	"testing"
)

func TestPlans(t *testing.T) {
	p, err := LoadPlans()
	if err != nil {
		t.Fatal(err)
	}
	if p.Currency != "USD" || p.BillingInterval != "month" {
		t.Errorf("currency %q interval %q", p.Currency, p.BillingInterval)
	}
	// Checkout product names are fixed by the merchant review and must match the dashboard.
	want := map[string]struct {
		price int
		name  string
	}{
		"pro":   {19, "AgentSlot Pro Seat"},
		"basic": {9, "AgentSlot Basic Seat"},
	}
	if len(p.Seats) != len(want) {
		t.Fatalf("%d seat tiers, want %d", len(p.Seats), len(want))
	}
	for tier, w := range want {
		s, ok := p.Seat(tier)
		if !ok {
			t.Fatalf("missing tier %s", tier)
		}
		if s.PriceMonthly != w.price || s.CheckoutProductName != w.name {
			t.Errorf("%s = %+v", tier, s)
		}
	}
	if p.FreeBridgeSlots != 5 || p.BridgeBonusPerPro != 5 || p.BridgeBonusPerBasic != 2 ||
		p.GracePeriodHours != 72 || p.SuspensionDays != 7 || p.EgressCooldownHours != 72 {
		t.Errorf("billing periods = %+v", p)
	}
	if p.SupportResponseBusinessDays <= 0 || p.SupportResponseBusinessDays > 3 {
		t.Errorf("support response %d business days exceeds the 3-day merchant requirement", p.SupportResponseBusinessDays)
	}
}

func TestGatewayErrors(t *testing.T) {
	errs, err := LoadGatewayErrors()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, e := range errs {
		if e.Type == "" || seen[e.Type] {
			t.Errorf("empty or duplicate type %q", e.Type)
		}
		seen[e.Type] = true
		if http.StatusText(e.Status) == "" || e.Status < 400 {
			t.Errorf("%s: invalid status %d", e.Type, e.Status)
		}
		for name, s := range map[string]string{"summary.en": e.Summary.EN, "summary.zh": e.Summary.ZH, "action.en": e.Action.EN, "action.zh": e.Action.ZH} {
			if s == "" {
				t.Errorf("%s: %s is empty", e.Type, name)
			}
		}
	}
}
