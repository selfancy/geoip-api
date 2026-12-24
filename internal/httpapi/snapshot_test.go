//go:build full

package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"geoip-api/internal/config"
	"geoip-api/internal/geoip"
)

func TestFullSnapshot(t *testing.T) {
	dir := os.Getenv("FULL_SNAPSHOT")
	if dir == "" {
		t.Skip("set FULL_SNAPSHOT to an extracted image snapshot")
	}
	t.Setenv("CATALOG_PATH", filepath.Join(dir, "catalog.db"))
	cfg := config.Config{DataDir: filepath.Join(dir, "data")}
	m := geoip.New()
	defer m.Close()
	for _, kind := range []geoip.Kind{geoip.KindASN, geoip.KindCity, geoip.KindCountry} {
		if err := m.Load(kind, cfg.DatabasePath(string(kind))); err != nil {
			t.Fatal(err)
		}
	}
	s := New(m, nil, false, slog.Default(), time.Now())
	if err := s.OpenCatalog(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.CloseCatalog(); err != nil {
			t.Error(err)
		}
	}()
	h := s.Handler()
	for _, path := range []string{"/country/query?region_code=CA&country_code=US", "/region/query?region_code=CA&country_code=US", "/city/query?city_code=1796236&keyword=Shanghai&lang=zh", "/city/query?page_size=2", "/location/search?keyword=Paris", "/city/nearby?latitude=31.23&longitude=121.47", "/location/reverse?latitude=31.23&longitude=121.47", "/postal/query?country_code=US&post_code=94043", "/asn/query?asn=15169", "/ip/network?ip=8.8.8.8", "/timezone?ip=8.8.8.8", "/openapi.json"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			var body map[string]any
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["total"] == float64(0) {
				t.Fatalf("%d: %.240s", w.Code, w.Body.String())
			}
		})
	}
}
