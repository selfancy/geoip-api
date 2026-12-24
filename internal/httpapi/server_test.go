package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestParseIP(t *testing.T) {
	for _, tc := range []struct {
		name, query, cf, real, forwarded, remote, want string
	}{
		{"explicit", "?ip=8.8.8.8", "1.1.1.1", "", "", "", "8.8.8.8"},
		{"invalid explicit", "?ip=bad", "1.1.1.1", "", "", "", ""},
		{"cloudflare", "", "1.1.1.1", "8.8.8.8", "9.9.9.9", "", "1.1.1.1"},
		{"real", "?ip=", "unknown", "8.8.8.8", "9.9.9.9", "", "8.8.8.8"},
		{"forwarded", "", "", "", "unknown, 2001:db8::1, 10.0.0.1", "", "2001:db8::1"},
		{"ipv6 peer", "", "", "", "bad", "[2001:db8::2]:8080", "2001:db8::2"},
		{"ipv4 peer", "", "", "", "", "192.0.2.1:1234", "192.0.2.1"},
		{"missing", "", "", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/geoip"+tc.query, nil)
			r.RemoteAddr = tc.remote
			r.Header.Set("CF-Connecting-IP", tc.cf)
			r.Header.Set("X-Real-IP", tc.real)
			r.Header.Set("X-Forwarded-For", tc.forwarded)
			w := httptest.NewRecorder()
			ip, ok := parseIP(w, r)
			if tc.want == "" {
				if ok || w.Code != 400 {
					t.Fatalf("expected 400, got %d for %v", w.Code, ip)
				}
			} else if !ok || ip.String() != tc.want {
				t.Fatalf("got %v, want %s", ip, tc.want)
			}
		})
	}
}
