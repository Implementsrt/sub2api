package upstreampricing

import "testing"

func TestRelayRechargePageURL(t *testing.T) {
	for _, tc := range []struct {
		name, provider, base, custom, want string
	}{
		{"newapi", "newapi", "https://example.com", "", "https://example.com/console/topup"},
		{"sub2api", "sub2api", "https://example.com/", "", "https://example.com/purchase"},
		{"base_path", "newapi", "https://example.com/panel/", "", "https://example.com/panel/console/topup"},
		{"sub2api_base_path", "sub2api", "https://example.com/panel", "", "https://example.com/panel/purchase"},
		{"custom", "newapi", "https://example.com", "https://pay.example.com/recharge?plan=1", "https://pay.example.com/recharge?plan=1"},
		{"blank_custom", "sub2api", "https://example.com", " \t ", "https://example.com/purchase"},
		{"invalid_base", "newapi", "javascript:alert(1)", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := (RelayAccount{Provider: tc.provider, BaseURL: tc.base, RechargeURL: tc.custom}).rechargePageURL()
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
