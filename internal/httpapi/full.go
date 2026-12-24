//go:build full

package httpapi

import (
	"net/http"
	"os"
	"strings"

	"geoip-api/internal/full"
	"geoip-api/internal/geoip"
)

type edition struct{ catalog *full.Service }

func requestLanguage(r *http.Request) string {
	return full.ResolveLanguage(r.URL.Query().Get("lang"), r.Header.Get("Accept-Language"))
}

func (s *Server) OpenCatalog() error {
	path := os.Getenv("CATALOG_PATH")
	if path == "" {
		path = "/app/catalog.db"
	}
	db, err := full.Open(path, s.cacheEnabled)
	if err != nil {
		return err
	}
	s.catalog = db
	return nil
}
func (s *Server) CloseCatalog() error { return s.catalog.Close() }
func addCityCode(out map[string]any, c *geoip.City) {
	if c.Code > 0 {
		out["city_code"] = c.Code
	}
}

type endpoint struct{ path, summary, params string }

const filters = "country_code region_code keyword lang page page_size"
const reference = "country_code keyword page page_size"

var catalogRoutes = []endpoint{
	{"/country/query", "Countries including territories", filters},
	{"/region/query", "First-level administrative divisions", filters},
	{"/city/query", "Cities and towns", filters + " city_code level"},
	{"/location/search", "Search countries, regions and cities", filters + " type city_code level"},
	{"/postal/query", "Postal codes", "country_code region_code post_code keyword lang page page_size"},
	{"/asn/query", "ASN directory", "asn keyword page page_size"},
	{"/continent/query", "Continents", reference + " lang"},
	{"/phone/query", "Calling codes", reference + " lang"},
	{"/currency/query", "Currencies", reference + " lang"},
	{"/language/query", "Language names in lang, then Accept-Language, then English", reference + " lang"},
	{"/city/nearby", "Nearby cities by distance (km)", "!latitude !longitude radius country_code region_code lang page page_size level"},
	{"/location/reverse", "Nearest city, not a boundary lookup", "!latitude !longitude radius country_code region_code lang level"},
	{"/location/distance", "Great-circle distance (km)", "!latitude1 !longitude1 !latitude2 !longitude2"},
}
var ipRoutes = []endpoint{
	{"/ip", "Client IP", "ip format"}, {"/ip/info", "IP properties", "ip"}, {"/ip/network", "Matching MMDB prefix", "ip database"},
	{"/region", "IP region", "ip lang"}, {"/timezone", "Local time for an IP", "ip"},
	{"/timezone/query", "IANA time zones", reference}, {"/timezone/convert", "Convert local time", "!from !to !time"},
}

func (s *Server) registerExtra(mux *http.ServeMux) {
	s.registerFullIP(mux)
	for _, e := range catalogRoutes {
		mux.Handle("GET "+e.path, s.catalog)
	}
}

func addExtraDocs(paths map[string]any) {
	for _, group := range [][]endpoint{catalogRoutes, ipRoutes} {
		for _, e := range group {
			params := []any{}
			for _, field := range strings.Fields(e.params) {
				name := strings.TrimPrefix(field, "!")
				schema := map[string]any{"type": "string"}
				switch name {
				case "lang":
					schema["description"] = "Display language. Defaults to Accept-Language, then English."
				case "page", "page_size", "city_code", "asn":
					schema["type"] = "integer"
					schema["minimum"] = 1
				case "latitude", "latitude1", "latitude2", "longitude", "longitude1", "longitude2", "radius":
					schema["type"] = "number"
				case "time":
					schema["example"] = "2026-01-01 12:00:00"
				case "from":
					schema["example"] = "UTC"
				case "to":
					schema["example"] = "Asia/Shanghai"
				case "format":
					schema["enum"] = []string{"json", "text"}
				case "database":
					schema["enum"] = []string{"asn", "city", "country"}
				case "type":
					schema["enum"] = []string{"country", "region", "city"}
				case "level":
					schema["enum"] = []string{"city", "town", "all"}
					schema["default"] = "city"
				}
				if name == "page" {
					schema["default"] = 1
				}
				if name == "page_size" {
					schema["default"] = 100
					schema["maximum"] = 500
				}
				params = append(params, map[string]any{"name": name, "in": "query", "required": name != field, "schema": schema})
			}
			paths[e.path] = map[string]any{"get": map[string]any{"summary": e.summary, "parameters": params, "responses": map[string]any{"200": response("Result"), "400": response("Invalid parameters")}}}
		}
	}
	body := map[string]any{"type": "object", "required": []string{"ips"}, "properties": map[string]any{"ips": map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "minItems": 1, "maxItems": 100, "example": []string{"8.8.8.8", "1.1.1.1"}}, "lang": map[string]string{"type": "string"}}}
	paths["/geoip/batch"] = map[string]any{"post": map[string]any{"summary": "Look up up to 100 addresses in order", "requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": body}}}, "responses": map[string]any{"200": response("Ordered results"), "400": response("Invalid request")}}}
}
