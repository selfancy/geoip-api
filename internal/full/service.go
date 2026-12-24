//go:build full

package full

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"geoip-api/internal/cache"
	_ "modernc.org/sqlite"
)

type Service struct {
	db        *sql.DB
	responses *cache.Cache
}

// Open reads a versioned snapshot that is replaced only with the image.
func Open(path string, cacheEnabled bool) (*Service, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro&immutable=1&_pragma=temp_store(memory)&_pragma=cache_size(-8192)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec("SELECT tier, feature_code, locality_type FROM places LIMIT 0"); err != nil {
		return nil, errors.Join(fmt.Errorf("rebuild the full catalog: %w", err), db.Close())
	}
	for _, table := range []string{"places", "names", "spatial", "names_fts", "postal", "asns", "labels"} {
		var n int
		if err = db.QueryRow("SELECT 1 FROM " + table + " LIMIT 1").Scan(&n); err != nil {
			return nil, errors.Join(fmt.Errorf("catalog %s: %w", table, err), db.Close())
		}
	}
	s := &Service{db: db}
	if cacheEnabled {
		s.responses = cache.New(1000, 30*time.Minute)
	}
	return s, nil
}

func (s *Service) Close() error { return s.db.Close() }

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Accept-Language")
	if s.responses != nil && len(r.URL.RawQuery) <= 1024 {
		key := r.URL.Path + "?" + r.URL.RawQuery + "|" + language(r)
		if data, ok := s.responses.Get(key); ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data.([]byte))
			return
		}
		w = &catalogWriter{ResponseWriter: w, cache: s.responses, key: key}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	if len(r.URL.Query().Get("keyword")) > 256 {
		fail(w, 400, "keyword exceeds 256 bytes")
		return
	}
	switch r.URL.Path {
	case "/city/nearby", "/location/reverse", "/location/distance":
		s.spatial(w, r)
	default:
		s.search(w, r)
	}
}

// Only cache complete, successful JSON documents. Large pages bypass the cache.
type catalogWriter struct {
	http.ResponseWriter
	cache *cache.Cache
	key   string
}

func language(r *http.Request) string {
	tag := strings.TrimSpace(r.URL.Query().Get("lang"))
	return ResolveLanguage(tag, r.Header.Get("Accept-Language"))
}

// ResolveLanguage uses the same locale for the IP reader, catalog and cache.
func ResolveLanguage(tag, header string) string {
	if strings.TrimSpace(tag) == "" {
		tag, _, _ = strings.Cut(header, ",")
	}
	tag, _, _ = strings.Cut(tag, ";")
	base, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(tag)), "_", "-"), "-")
	switch base {
	case "zh":
		return "zh-CN"
	case "pt":
		return "pt-BR"
	case "ja", "fr", "de", "es", "ru":
		return base
	}
	return "en"
}

// A larger tier includes all smaller tiers. Non-city rows always use tier zero.
func maxTier(level string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "city":
		return 0, nil
	case "town":
		return 1, nil
	case "all":
		return 2, nil
	default:
		return 0, errors.New("level must be city, town or all")
	}
}

func pagination(r *http.Request) (int, int, error) {
	q := r.URL.Query()
	page, size := 1, 100
	var err error
	if q.Has("page") {
		page, err = strconv.Atoi(q.Get("page"))
		if err != nil || page < 1 || page > 2147483647 {
			return 0, 0, errors.New("invalid page")
		}
	}
	if q.Has("page_size") {
		size, err = strconv.Atoi(q.Get("page_size"))
		if err != nil || size < 1 || size > 500 {
			return 0, 0, errors.New("page_size must be between 1 and 500")
		}
	}
	return page, size, nil
}
func respond(w http.ResponseWriter, status int, value any) {
	if cw, ok := w.(*catalogWriter); ok && status == http.StatusOK {
		data, err := json.Marshal(value)
		if err != nil {
			fail(w, 500, "cannot encode catalog response")
			return
		}
		if len(data) <= 64<<10 {
			cw.cache.Set(cw.key, data)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"code": http.StatusText(status), "message": message})
}
func paged(w http.ResponseWriter, total, page, size int, items any) {
	respond(w, 200, map[string]any{"total": total, "page": page, "page_size": size, "items": items})
}
