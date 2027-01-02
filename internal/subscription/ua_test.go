package subscription

import "testing"

func TestDetectClientFormat(t *testing.T) {
	cases := []struct {
		name      string
		ua        string
		accept    string
		wantFmt   string
		wantBrows bool
	}{
		{"clash verge", "clash-verge/v2.0.3", "*/*", "clash", false},
		{"flclash", "FlClash/v0.8.71 clash-verge Platform/android", "text/html,*/*", "clash", false},
		{"mihomo party", "Mihomo/1.19.0", "*/*", "clash", false},
		{"stash", "Stash/2.7.2 Clash/1.0", "*/*", "clash", false},
		{"nyanpasu", "clash-nyanpasu/1.6.1", "*/*", "clash", false},
		{"koala clash", "koala-clash/0.2.0", "*/*", "clash", false},
		{"sfa sing-box", "SFA/1.11.0 (123; sing-box 1.11.0)", "*/*", "singbox", false},
		{"sfi standalone", "SFI/1.11.0 CFNetwork/1568", "*/*", "singbox", false},
		{"sfm standalone", "SFM/1.11.0", "*/*", "singbox", false},
		{"sft standalone", "SFT/1.11.0", "*/*", "singbox", false},
		{"hiddify", "HiddifyNext/2.5.7 (android)", "*/*", "singbox", false},
		{"karing", "Karing/1.0.30", "*/*", "singbox", false},
		{"nekobox", "NekoBox/Android/1.3.4", "*/*", "singbox", false},
		{"nekoray", "NekoRay/3.26", "*/*", "singbox", false},
		{"shadowrocket", "Shadowrocket/2390 CFNetwork/1498.700.2 Darwin/23.6.0", "*/*", "shadowrocket", false},
		{"v2rayn", "v2rayN/7.10.2", "*/*", "v2rayn", false},
		{"v2rayng", "v2rayNG/1.9.15", "*/*", "v2rayn", false},
		{"v2box", "V2Box/5.0", "*/*", "base64", false},
		{"curl", "curl/8.5.0", "*/*", "base64", false},
		{"wget", "Wget/1.21.4", "*/*", "base64", false},
		{"go client", "Go-http-client/1.1", "*/*", "base64", false},
		{"chrome html", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36", "text/html,application/xhtml+xml", FormatHTML, true},
		{"safari html", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile Safari/604.1", "text/html", FormatHTML, true},
		{"firefox html", "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "text/html", FormatHTML, true},
		{"edge html", "Mozilla/5.0 (Windows NT 10.0) Edg/131.0.0.0", "text/html", FormatHTML, true},
		{"safari no html accept", "Mozilla/5.0 Version/18.0 Safari/605.1.15", "*/*", "base64", false},
		{"safari token does not match sfa", "Safari/605.1.15", "application/json", "base64", false},
		{"empty headers", "", "", "base64", false},
		{"browser with clash override", "Mozilla/5.0 ClashMetaForAndroid/2.11.0", "text/html", "clash", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotFmt, gotBrows := DetectClientFormat(tc.ua, tc.accept)
			if gotFmt != tc.wantFmt || gotBrows != tc.wantBrows {
				t.Fatalf("DetectClientFormat(%q, %q) = (%q, %v), want (%q, %v)",
					tc.ua, tc.accept, gotFmt, gotBrows, tc.wantFmt, tc.wantBrows)
			}
		})
	}
}
