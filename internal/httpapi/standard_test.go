//go:build !full

package httpapi

import (
	"geoip-api/internal/geoip"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStandardRoutes(t *testing.T) {
	s := New(geoip.New(), nil, false, slog.Default(), time.Now())
	h := s.Handler()
	for _, path := range []string{"/ip", "/country/query", "/city/query", "/location/search", "/geoip/batch", "/timezone"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Errorf("unexpected standard route %s", path)
		}
	}
	fields := map[string]any{}
	addCityFields(fields, &geoip.City{Code: 123})
	if _, ok := fields["city_code"]; ok {
		t.Fatal("city_code is full-only")
	}
}
