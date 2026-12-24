//go:build full

package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"geoip-api/internal/full"
	"geoip-api/internal/geoip"
)

func (s *Server) registerFullIP(mux *http.ServeMux) {
	mux.HandleFunc("GET /ip", s.clientIP)
	mux.HandleFunc("GET /ip/info", ipInfo)
	mux.HandleFunc("GET /ip/network", s.ipNetwork)
	mux.HandleFunc("POST /geoip/batch", s.batchLookup)
	mux.HandleFunc("GET /region", s.ipRegion)
	mux.HandleFunc("GET /timezone", s.ipTimezone)
	mux.HandleFunc("GET /timezone/query", queryTimezones)
	mux.HandleFunc("GET /timezone/convert", convertTimezone)
}

func ipVersion(ip net.IP) int {
	if ip.To4() != nil {
		return 4
	}
	return 6
}

func (s *Server) clientIP(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	switch r.URL.Query().Get("format") {
	case "", "json":
		writeJSON(w, http.StatusOK, map[string]any{"ip": ip.String(), "version": ipVersion(ip)})
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if _, err := io.WriteString(w, ip.String()); err != nil {
			s.log.Debug("write IP failed", "error", err)
		}
	default:
		writeError(w, http.StatusBadRequest, "format must be json or text")
	}
}

func ipInfo(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ip": ip.String(), "version": ipVersion(ip), "is_private": ip.IsPrivate(),
		"is_loopback": ip.IsLoopback(), "is_multicast": ip.IsMulticast(),
		"is_link_local":  ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast(),
		"is_unspecified": ip.IsUnspecified(), "is_global_unicast": ip.IsGlobalUnicast(),
	})
}

func (s *Server) ipNetwork(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	kind := geoip.Kind(r.URL.Query().Get("database"))
	switch kind {
	case "":
		kind = geoip.KindASN
	case geoip.KindASN, geoip.KindCountry, geoip.KindCity:
	default:
		writeError(w, http.StatusBadRequest, "database must be asn, city, or country")
		return
	}
	network, err := s.manager.Network(kind, ip)
	if err != nil || network == "" {
		writeError(w, http.StatusNotFound, "network is not available for this IP")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ip": ip.String(), "database": kind, "network": network})
}

func (s *Server) batchLookup(w http.ResponseWriter, r *http.Request) {
	var input struct {
		IPs  []string `json:"ips"`
		Lang string   `json:"lang"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || len(input.IPs) == 0 || len(input.IPs) > 100 {
		writeError(w, http.StatusBadRequest, "expected a JSON object containing 1 to 100 IP addresses")
		return
	}
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	if lang == "" {
		lang = input.Lang
	}
	lang = full.ResolveLanguage(lang, r.Header.Get("Accept-Language"))
	ips := make([]net.IP, len(input.IPs))
	for i, raw := range input.IPs {
		ips[i] = net.ParseIP(strings.TrimSpace(raw))
		if ips[i] == nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("ips[%d] must be a valid IPv4 or IPv6 address", i))
			return
		}
	}
	results := make([]map[string]any, 0, len(ips))
	for _, ip := range ips {
		if r.Context().Err() != nil {
			return
		}
		results = append(results, s.lookupAll(ip, lang))
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) ipRegion(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	value, err := s.query(geoip.KindCity, ip, requestLanguage(r))
	city, ok := value.(*geoip.City)
	if err != nil || !ok || city == nil || (city.RegionCode == "" && city.RegionName == "") {
		writeError(w, http.StatusNotFound, "region is not available for this IP")
		return
	}
	result := map[string]string{"ip": ip.String()}
	if city.RegionCode != "" {
		result["region_code"] = city.RegionCode
	}
	if city.RegionName != "" {
		result["region_name"] = city.RegionName
	}
	writeJSON(w, http.StatusOK, result)
}

const zoneLayout = "2006-01-02 15:04:05"

// Cache the locations, not their offsets: DST can change between requests.
type zoneEntry struct {
	country  string
	location *time.Location
}

var zoneTable = sync.OnceValues(func() ([]zoneEntry, error) {
	data, err := os.ReadFile("/usr/share/zoneinfo/zone.tab")
	if err != nil {
		return nil, err
	}
	var zones []zoneEntry
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		loc, err := time.LoadLocation(fields[2])
		if err != nil {
			return nil, err
		}
		zones = append(zones, zoneEntry{fields[0], loc})
	}
	if len(zones) == 0 {
		return nil, errors.New("empty time zone table")
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].location.String() < zones[j].location.String() })
	return zones, nil
})

func zoneDetails(local time.Time) map[string]any {
	abbr, offset := local.Zone()
	return map[string]any{"abbreviation": abbr, "utc_offset": local.Format("-07:00"), "utc_offset_seconds": offset, "is_dst": local.IsDST()}
}

func (s *Server) ipTimezone(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r)
	if !ok {
		return
	}
	value, err := s.query(geoip.KindCity, ip, "en")
	city, ok := value.(*geoip.City)
	if err != nil || !ok || city == nil || city.TimeZone == "" {
		writeError(w, http.StatusNotFound, "time zone is not available for this IP")
		return
	}
	loc, err := time.LoadLocation(city.TimeZone)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "time zone data is unavailable")
		return
	}
	local := time.Now().In(loc)
	result := zoneDetails(local)
	result["ip"], result["time_zone"] = ip.String(), city.TimeZone
	result["local_time"], result["utc_time"] = local.Format(zoneLayout), local.UTC().Format(zoneLayout)
	writeJSON(w, http.StatusOK, result)
}

func queryTimezones(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, size := 1, 100
	var err error
	if q.Has("page") {
		page, err = strconv.Atoi(q.Get("page"))
	}
	if err == nil && q.Has("page_size") {
		size, err = strconv.Atoi(q.Get("page_size"))
	}
	if err != nil || page < 1 || size < 1 || size > 500 {
		writeError(w, http.StatusBadRequest, "page must be positive and page_size must be between 1 and 500")
		return
	}
	zones, err := zoneTable()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "time zone table is unavailable")
		return
	}
	country := strings.ToUpper(strings.TrimSpace(q.Get("country_code")))
	keyword := strings.ToLower(strings.TrimSpace(q.Get("keyword")))
	now := time.Now()
	items := make([]map[string]any, 0, size)
	total := 0
	for _, zone := range zones {
		code := zone.location.String()
		if country != "" && country != zone.country || !strings.Contains(strings.ToLower(code), keyword) {
			continue
		}
		// Divide the bounded row index instead of multiplying an arbitrary page number.
		selected := total/size == page-1
		total++
		if !selected {
			continue
		}
		item := zoneDetails(now.In(zone.location))
		item["country_code"], item["code"] = zone.country, code
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "page": page, "page_size": size, "items": items})
}

func convertTimezone(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" || to == "" || from == "Local" || to == "Local" {
		writeError(w, http.StatusBadRequest, "from and to must be IANA time zones")
		return
	}
	src, err := time.LoadLocation(from)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid source time zone")
		return
	}
	dst, err := time.LoadLocation(to)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid destination time zone")
		return
	}
	raw := q.Get("time")
	instant, err := time.ParseInLocation(zoneLayout, raw, src)
	// ParseInLocation can normalize a nonexistent wall time during a DST jump.
	if err != nil || instant.Format(zoneLayout) != raw {
		writeError(w, http.StatusBadRequest, "time must be a valid local time in YYYY-MM-DD HH:mm:ss format")
		return
	}
	local := instant.In(dst)
	result := zoneDetails(local)
	result["from"], result["to"] = from, to
	result["time"], result["converted_time"] = raw, local.Format(zoneLayout)
	writeJSON(w, http.StatusOK, result)
}
