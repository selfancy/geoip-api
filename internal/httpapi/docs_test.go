package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"geoip-api/internal/geoip"
)

func TestDocumentationLanguages(t *testing.T) {
	h := New(geoip.New(), nil, false, slog.Default(), time.Now()).Handler()
	for _, tc := range []struct{ query, header, want string }{
		{"", "", "en"}, {"", "zh-CN,en;q=0.5", "zh"}, {"?lang=en", "zh", "en"},
		{"", "zh;q=0.5,en;q=0.9", "en"}, {"", "zh-TW", "zh"}, {"", "ja", "en"},
		{"?lang=zh", "en", "zh"}, {"?lang=zh-CN", "", "zh"}, {"?lang=fr", "zh", "en"},
	} {
		for _, path := range []string{"/doc.html", "/openapi.json", "/openai.json"} {
			r := httptest.NewRequest("GET", path+tc.query, nil)
			r.Header.Set("Accept-Language", tc.header)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || w.Header().Get("Content-Language") != tc.want || w.Header().Get("Vary") != "Accept-Language" {
				t.Fatalf("%s %+v: %v", path, tc, w.Header())
			}
			if path == "/doc.html" {
				if !strings.Contains(w.Body.String(), `href="./openapi.json?lang=`+tc.want+`"`) || !strings.Contains(w.Body.String(), `href="?lang=`+tc.want+`" lang="`+tc.want+`" aria-current="page"`) {
					t.Fatal(w.Body.String())
				}
				continue
			}
			var spec struct {
				Paths map[string]map[string]struct {
					Summary    string
					Parameters []struct{ Description string }
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil || len(spec.Paths) < 5 {
				t.Fatalf("invalid spec: %v", err)
			}
			for route, methods := range spec.Paths {
				for _, op := range methods {
					if op.Summary == "" || (op.Summary == zhSummaries[route]) != (tc.want == "zh") {
						t.Fatalf("%s %s %s", route, tc.want, op.Summary)
					}
					for _, p := range op.Parameters {
						if p.Description == "" {
							t.Fatalf("missing parameter description on %s", route)
						}
					}
				}
			}
		}
	}
}
