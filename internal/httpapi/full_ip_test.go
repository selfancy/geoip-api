//go:build full

package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"geoip-api/internal/cache"
	"geoip-api/internal/geoip"
)

func TestFullIP(t *testing.T) {
	s := &Server{manager: geoip.New(), log: slog.Default(), cache: cache.New(10, time.Minute), cacheEnabled: true}
	mux := http.NewServeMux()
	s.registerFullIP(mux)
	makeRequest := func(t *testing.T) func(string, string, string, int) string {
		return func(method, path, body string, status int) string {
			t.Helper()
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("X-Real-IP", "2001:db8::1")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != status {
				t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
			}
			return w.Body.String()
		}
	}
	t.Run("IP formats", func(t *testing.T) {
		request := makeRequest(t)
		if got := request("GET", "/ip?format=text", "", 200); got != "2001:db8::1" {
			t.Fatal(got)
		}
		if got := request("GET", "/ip", "", 200); !strings.Contains(got, `"version":6`) {
			t.Fatal(got)
		}
		if got := request("GET", "/ip/info?ip=10.0.0.1", "", 200); !strings.Contains(got, `"is_private":true`) {
			t.Fatal(got)
		}
		request("GET", "/ip?format=xml", "", 400)
		request("GET", "/ip/network?database=bad", "", 400)
		for _, path := range []string{"/ip/network", "/region", "/timezone"} {
			request("GET", path, "", 404)
			request("GET", path+"?ip=invalid", "", 400)
		}
	})
	t.Run("batch order and limits", func(t *testing.T) {
		request := makeRequest(t)
		request("GET", "/geoip/batch", "", 405)
		for _, body := range []string{`{}`, `{"ips":[]}`, `{"ips":["bad"]}`, `{"ips":["::1"]}{}`, `{"ips":[` + strings.Repeat(`"::1",`, 100) + `"::1"]}`} {
			request("POST", "/geoip/batch", body, 400)
		}
		body := request("POST", "/geoip/batch", `{"ips":["::1","127.0.0.1","::1"],"lang":"zh"}`, 200)
		var got []struct {
			IP string `json:"ip"`
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil || len(got) != 3 || got[0].IP != "::1" || got[1].IP != "127.0.0.1" || got[2].IP != "::1" {
			t.Fatal(body, err)
		}
	})
	t.Run("zone filters and pagination", func(t *testing.T) {
		request := makeRequest(t)
		body := request("GET", "/timezone/query?country_code=cn&keyword=SHANGHAI&page_size=1", "", 200)
		if !strings.Contains(body, `"code":"Asia/Shanghai"`) || !strings.Contains(body, `"total":1`) {
			t.Fatal(body)
		}
		if got := request("GET", "/timezone/query?page=999999999&page_size=500", "", 200); !strings.Contains(got, `"items":[]`) {
			t.Fatal(got)
		}
		for _, q := range []string{"page_size=501", "page=0", "page_size=x"} {
			request("GET", "/timezone/query?"+q, "", 400)
		}
	})
	t.Run("DST and partial hours", func(t *testing.T) {
		request := makeRequest(t)
		body := request("GET", "/timezone/convert?from=Asia/Kathmandu&to=America/New_York&time=2025-07-01+12:00:00", "", 200)
		if !strings.Contains(body, `"converted_time":"2025-07-01 02:15:00"`) || !strings.Contains(body, `"is_dst":true`) {
			t.Fatal(body)
		}
		request("GET", "/timezone/convert?from=America/New_York&to=UTC&time=2025-03-09+02:30:00", "", 400)
		request("GET", "/timezone/convert?from=UTC&to=invalid&time=2025-03-09+02:30:00", "", 400)
		request("GET", "/timezone/convert", "", 400)
	})
}
