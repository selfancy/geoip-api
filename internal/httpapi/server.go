package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"geoip-api/internal/cache"
	"geoip-api/internal/geoip"
)

type Server struct {
	manager      *geoip.Manager
	cache        *cache.Cache
	cacheEnabled bool
	log          *slog.Logger
	startedAt    time.Time
}

func New(manager *geoip.Manager, c *cache.Cache, enabled bool, log *slog.Logger, startedAt time.Time) *Server {
	return &Server{manager: manager, cache: c, cacheEnabled: enabled, log: log, startedAt: startedAt}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/geoip", s.all)
	mux.HandleFunc("/country", s.single(geoip.KindCountry))
	mux.HandleFunc("/city", s.single(geoip.KindCity))
	mux.HandleFunc("/asn", s.single(geoip.KindASN))
	mux.HandleFunc("/openapi.json", s.openapi)
	mux.HandleFunc("/doc.html", s.docs)
	return logging(mux, s.log)
}

// health returns process and database lifecycle information for container checks.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	databases := make(map[string]any)
	for name, status := range s.manager.Status() {
		item := map[string]any{"loaded": status.Loaded}
		if status.LoadedAt != nil {
			item["loaded_at"] = formatTime(*status.LoadedAt)
		}
		if status.UpdatedAt != nil {
			item["updated_at"] = formatTime(*status.UpdatedAt)
		}
		databases[name] = item
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "started_at": formatTime(s.startedAt), "databases": databases})
}

func (s *Server) all(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	language := requestLanguage(r)
	result := map[string]any{"ip": ip.String()}
	if value, err := s.query(geoip.KindCountry, ip, language); err == nil {
		country := value.(*geoip.Country)
		if country.ISOCode != "" || country.Name != "" {
			result["country_code"], result["country_name"] = country.ISOCode, country.Name
		}
	}
	if value, err := s.query(geoip.KindCity, ip, language); err == nil {
		city := value.(*geoip.City)
		if city.HasData() {
			addCityFields(result, city)
		}
	}
	if value, err := s.query(geoip.KindASN, ip, language); err == nil {
		asn := value.(*geoip.ASN)
		if asn.Number != 0 || asn.Org != "" {
			result["asn"], result["asn_org"], result["isp"] = asn.Number, asn.Org, asn.Org
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) single(kind geoip.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip, ok := parseIP(w, r)
		if !ok {
			return
		}
		value, err := s.query(kind, ip, requestLanguage(r))
		if err != nil {
			code := http.StatusServiceUnavailable
			if !s.manager.Has(kind) {
				code = http.StatusNotFound
			}
			writeError(w, code, string(kind)+" database is not available")
			return
		}
		result := map[string]any{"ip": ip.String()}
		hasData := true
		switch kind {
		case geoip.KindCountry:
			country := value.(*geoip.Country)
			if country.ISOCode != "" || country.Name != "" {
				result["country_code"], result["country_name"] = country.ISOCode, country.Name
			} else {
				hasData = false
			}
		case geoip.KindCity:
			city := value.(*geoip.City)
			if city.HasData() {
				addCityFields(result, city)
			} else {
				hasData = false
			}
		case geoip.KindASN:
			asn := value.(*geoip.ASN)
			if asn.Number != 0 || asn.Org != "" {
				result["asn"], result["asn_org"], result["isp"] = asn.Number, asn.Org, asn.Org
			} else {
				hasData = false
			}
		}
		if !hasData {
			writeError(w, http.StatusNotFound, string(kind)+" data is not available for this IP")
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func (s *Server) query(kind geoip.Kind, ip net.IP, language string) (any, error) {
	// Include the language and database version so cached responses never cross either boundary.
	key := fmt.Sprintf("%s:%s:%s:%d", kind, ip.String(), language, s.manager.Version(kind))
	if s.cacheEnabled {
		if value, ok := s.cache.Get(key); ok {
			return value, nil
		}
	}
	value, err := s.manager.Query(kind, ip, language)
	if err != nil {
		return nil, err
	}
	if s.cacheEnabled {
		s.cache.Set(key, value)
	}
	return value, nil
}

func (s *Server) docs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>GeoIP API Docs</title><link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"></head><body><div id="swagger-ui"></div><script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script><script>window.onload=()=>SwaggerUIBundle({url:'/openapi.json',dom_id:'#swagger-ui'});</script></body></html>`)); err != nil {
		s.log.Debug("write swagger page failed", "error", err)
	}
}

func (s *Server) openapi(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3", "info": map[string]any{"title": "GeoIP API", "version": "1.0.0"},
		"paths": map[string]any{
			"/healthz": map[string]any{"get": map[string]any{"summary": "Service status", "responses": map[string]any{"200": response("Service status")}}},
			"/geoip":   queryPath("Combined lookup"), "/country": queryPath("Country lookup"), "/city": queryPath("City lookup"), "/asn": queryPath("ASN lookup"),
		},
	})
}

func queryPath(summary string) map[string]any {
	return map[string]any{"get": map[string]any{
		"summary": summary,
		"parameters": []any{
			map[string]any{"name": "ip", "in": "query", "required": false, "description": "IPv4 or IPv6 address. Leave blank to use CF-Connecting-IP, X-Real-IP, the first valid X-Forwarded-For address, or the connection address, in that order.", "schema": map[string]any{"type": "string"}},
			map[string]any{"name": "lang", "in": "query", "required": false, "description": "Display language. Uses Accept-Language when omitted, then defaults to en.", "schema": map[string]any{"type": "string", "example": "zh-CN"}},
		},
		"responses": map[string]any{"200": response("Lookup result"), "400": response("Invalid or unavailable IP address"), "404": response("Database is not configured"), "503": response("Database is not loaded")},
	}}
}

func requestLanguage(r *http.Request) string {
	if value := strings.TrimSpace(r.URL.Query().Get("lang")); value != "" {
		return normalizeLanguage(value)
	}
	if value := strings.TrimSpace(r.Header.Get("Accept-Language")); value != "" {
		return normalizeLanguage(strings.Split(value, ",")[0])
	}
	return "en"
}

// normalizeLanguage converts common language forms such as zh, zh_CN, and zh-cn.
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

func response(description string) map[string]any { return map[string]any{"description": description} }

func formatTime(value time.Time) string {
	return value.In(time.Local).Format("2006-01-02 15:04:05")
}

func addCityFields(result map[string]any, city *geoip.City) {
	if city.RegionCode != "" {
		result["region_code"] = city.RegionCode
	}
	if city.RegionName != "" {
		result["region_name"] = city.RegionName
	}
	if city.Name != "" {
		result["city"] = city.Name
	}
	if city.PostalCode != "" {
		result["post_code"] = city.PostalCode
	}
	if city.TimeZone != "" {
		result["time_zone"] = city.TimeZone
	}
	if city.Latitude != 0 {
		result["latitude"] = city.Latitude
	}
	if city.Longitude != 0 {
		result["longitude"] = city.Longitude
	}
}

func parseIP(w http.ResponseWriter, r *http.Request) (net.IP, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("ip"))
	if raw != "" {
		if ip := net.ParseIP(raw); ip != nil {
			return ip, true
		}
		writeError(w, http.StatusBadRequest, "ip must be a valid IPv4 or IPv6 address")
		return nil, false
	}

	// Proxy headers are lookup hints, not proof of client identity.
	for _, name := range []string{"CF-Connecting-IP", "X-Real-IP"} {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get(name))); ip != nil {
			return ip, true
		}
	}
	for _, line := range r.Header.Values("X-Forwarded-For") {
		for _, addr := range strings.Split(line, ",") {
			if ip := net.ParseIP(strings.TrimSpace(addr)); ip != nil {
				return ip, true
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip, true
	}
	writeError(w, http.StatusBadRequest, "unable to determine client IP")
	return nil, false
}
func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"code": http.StatusText(code), "message": message})
}
func logging(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		log.Debug("http request", "method", r.Method, "path", r.URL.Path)
	})
}
