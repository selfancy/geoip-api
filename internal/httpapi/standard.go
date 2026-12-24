//go:build !full

package httpapi

import (
	"geoip-api/internal/geoip"
	"net/http"
	"strings"
)

// The standard image does not open a catalog or register additional routes.
type edition struct{}

func (*Server) OpenCatalog() error            { return nil }
func (*Server) CloseCatalog() error           { return nil }
func (*Server) registerExtra(*http.ServeMux)  {}
func addExtraDocs(map[string]any)             {}
func addCityCode(map[string]any, *geoip.City) {}

func requestLanguage(r *http.Request) string {
	if value := strings.TrimSpace(r.URL.Query().Get("lang")); value != "" {
		return normalizeLanguage(value)
	}
	if value := strings.TrimSpace(r.Header.Get("Accept-Language")); value != "" {
		return normalizeLanguage(strings.Split(value, ",")[0])
	}
	return "en"
}

func normalizeLanguage(value string) string {
	value = strings.TrimSpace(strings.Split(value, ";")[0])
	value = strings.ReplaceAll(value, "_", "-")
	parts := strings.Split(value, "-")
	if len(parts) == 0 || parts[0] == "" {
		return "en"
	}
	parts[0] = strings.ToLower(parts[0])
	if len(parts) > 1 {
		parts[1] = strings.ToUpper(parts[1])
	}
	return strings.Join(parts, "-")
}
