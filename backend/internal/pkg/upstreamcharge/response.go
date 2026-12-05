// Package upstreamcharge observes explicit USD charges in a single upstream
// response. It never queries a panel or derives money from token/quota counts.
package upstreamcharge

import (
	"bytes"
	"math/big"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

type Charge struct {
	Amount string `json:"amount"`
	Source string `json:"source"`
}

var amountPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,18})?(?:[eE][+-]?[0-9]{1,2})?$`)

func normalizeAmount(raw string) (string, bool) {
	if len(raw) > 64 || !amountPattern.MatchString(raw) {
		return "", false
	}
	r, ok := new(big.Rat).SetString(raw)
	if !ok || r.Sign() < 0 || r.Cmp(big.NewRat(1000000000000, 1)) > 0 {
		return "", false
	}
	s := r.FloatString(18)
	rounded, _ := new(big.Rat).SetString(s)
	if rounded.Cmp(r) != 0 {
		return "", false
	}
	return strings.TrimRight(strings.TrimRight(s, "0"), "."), true
}

// Validated also validates persisted evidence; an explicit zero remains valid.
func (c *Charge) Validated() *Charge {
	if c == nil || !validSource(c.Source) {
		return nil
	}
	amount, ok := normalizeAmount(c.Amount)
	if !ok {
		return nil
	}
	return &Charge{Amount: amount, Source: c.Source}
}

var usagePaths = []string{"usage", "response.usage", "message.usage", "usageMetadata", "response.usageMetadata", "response.response.usageMetadata"}
var chargeFields = []string{"actual_cost", "cost_usd", "cost", "actualCost", "costUsd"}

func validSource(source string) bool {
	for _, path := range usagePaths {
		for _, field := range chargeFields {
			if source == path+"."+field {
				return true
			}
		}
	}
	return false
}

// Observer belongs to one forwarding attempt / WebSocket turn. Stream usage is
// cumulative: repeated amounts replace prior snapshots instead of being added.
type Observer struct{ charge *Charge }

func (o *Observer) Observe(payload []byte) {
	if o == nil || (!bytes.Contains(payload, []byte("cost")) && !bytes.Contains(payload, []byte("Cost"))) {
		return
	}
	if !gjson.ValidBytes(payload) {
		return
	}
	for _, path := range usagePaths {
		usage := gjson.GetBytes(payload, path)
		if !usage.IsObject() {
			continue
		}
		currency := usage.Get("currency")
		if currency.Exists() && (currency.Type != gjson.String || !strings.EqualFold(strings.TrimSpace(currency.String()), "USD")) {
			continue
		}
		for _, field := range chargeFields {
			v := usage.Get(field)
			if v.Type != gjson.Number && v.Type != gjson.String {
				continue
			}
			charge := (&Charge{Amount: v.String(), Source: path + "." + field}).Validated()
			if charge != nil {
				o.charge = charge
				return
			}
		}
	}
}

func (o *Observer) Charge() *Charge {
	if o == nil || o.charge == nil {
		return nil
	}
	copy := *o.charge
	return &copy
}
