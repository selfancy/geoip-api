package geoip

import (
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

type Kind string

const (
	KindASN     Kind = "asn"
	KindCity    Kind = "city"
	KindCountry Kind = "country"
)

type Record struct {
	IP      string   `json:"ip"`
	Country *Country `json:"country,omitempty"`
	City    *City    `json:"city,omitempty"`
	ASN     *ASN     `json:"asn,omitempty"`
}

type Country struct {
	ISOCode string `json:"iso_code,omitempty"`
	Name    string `json:"name,omitempty"`
}

type City struct {
	Code       uint    `json:"-"`
	Name       string  `json:"name,omitempty"`
	RegionCode string  `json:"region_code,omitempty"`
	RegionName string  `json:"region_name,omitempty"`
	PostalCode string  `json:"post_code,omitempty"`
	TimeZone   string  `json:"time_zone,omitempty"`
	Latitude   float64 `json:"latitude,omitempty"`
	Longitude  float64 `json:"longitude,omitempty"`
}

func (c *City) HasData() bool {
	return c.Name != "" || c.RegionCode != "" || c.RegionName != "" || c.PostalCode != "" || c.TimeZone != "" || c.Latitude != 0 || c.Longitude != 0
}

type ASN struct {
	Number uint   `json:"number,omitempty"`
	Org    string `json:"organization,omitempty"`
}

type Manager struct {
	mu        sync.RWMutex
	readers   map[Kind]*maxminddb.Reader
	paths     map[Kind]string
	versions  map[Kind]uint64
	loadedAt  map[Kind]time.Time
	updatedAt map[Kind]time.Time
}

func New() *Manager {
	return &Manager{readers: make(map[Kind]*maxminddb.Reader), paths: make(map[Kind]string), versions: make(map[Kind]uint64), loadedAt: make(map[Kind]time.Time), updatedAt: make(map[Kind]time.Time)}
}

// Load opens a new MMDB reader and atomically swaps it into the manager.
func (m *Manager) Load(kind Kind, path string) error {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return err
	}
	m.mu.Lock()
	old := m.readers[kind]
	m.readers[kind], m.paths[kind] = reader, path
	m.versions[kind]++
	m.loadedAt[kind] = time.Now().UTC()
	if info, statErr := os.Stat(path); statErr == nil {
		m.updatedAt[kind] = info.ModTime().UTC()
	} else {
		m.updatedAt[kind] = m.loadedAt[kind]
	}
	m.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func (m *Manager) Has(kind Kind) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.readers[kind] != nil
}

func (m *Manager) Version(kind Kind) uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.versions[kind]
}

type DatabaseStatus struct {
	Loaded    bool       `json:"loaded"`
	LoadedAt  *time.Time `json:"loaded_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func (m *Manager) Status() map[string]DatabaseStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	status := make(map[string]DatabaseStatus, 3)
	for _, kind := range []Kind{KindASN, KindCity, KindCountry} {
		item := DatabaseStatus{Loaded: m.readers[kind] != nil}
		if value, ok := m.loadedAt[kind]; ok {
			item.LoadedAt = timePtr(value)
		}
		if value, ok := m.updatedAt[kind]; ok {
			item.UpdatedAt = timePtr(value)
		}
		status[string(kind)] = item
	}
	return status
}

func (m *Manager) LoadedStatus() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return map[string]bool{"asn": m.readers[KindASN] != nil, "city": m.readers[KindCity] != nil, "country": m.readers[KindCountry] != nil}
}

func (m *Manager) Query(kind Kind, ip net.IP, language string) (any, error) {
	// Keep the read lock while using the reader so a concurrent reload cannot close it.
	m.mu.RLock()
	reader := m.readers[kind]
	if reader == nil {
		m.mu.RUnlock()
		return nil, fmt.Errorf("database %s is not loaded", kind)
	}
	var result any
	switch kind {
	case KindCountry:
		var record struct {
			Country struct {
				ISOCode string            `maxminddb:"iso_code"`
				Names   map[string]string `maxminddb:"names"`
			} `maxminddb:"country"`
		}
		if err := reader.Lookup(ip, &record); err != nil {
			m.mu.RUnlock()
			return nil, err
		}
		result = &Country{ISOCode: record.Country.ISOCode, Name: firstName(record.Country.Names, language)}
	case KindCity:
		var record struct {
			City struct {
				ID    uint              `maxminddb:"geoname_id"`
				Names map[string]string `maxminddb:"names"`
			} `maxminddb:"city"`
			Subdivisions []struct {
				ISOCode string            `maxminddb:"iso_code"`
				Names   map[string]string `maxminddb:"names"`
			} `maxminddb:"subdivisions"`
			Postal struct {
				Code string `maxminddb:"code"`
			} `maxminddb:"postal"`
			Location struct {
				Latitude  float64 `maxminddb:"latitude"`
				Longitude float64 `maxminddb:"longitude"`
				TimeZone  string  `maxminddb:"time_zone"`
			} `maxminddb:"location"`
			Country struct {
				ISOCode string            `maxminddb:"iso_code"`
				Names   map[string]string `maxminddb:"names"`
			} `maxminddb:"country"`
		}
		if err := reader.Lookup(ip, &record); err != nil {
			m.mu.RUnlock()
			return nil, err
		}
		city := &City{Name: firstName(record.City.Names, language), PostalCode: record.Postal.Code, TimeZone: record.Location.TimeZone, Latitude: record.Location.Latitude, Longitude: record.Location.Longitude}
		city.Code = record.City.ID
		if len(record.Subdivisions) > 0 {
			city.RegionCode = record.Subdivisions[0].ISOCode
			city.RegionName = firstName(record.Subdivisions[0].Names, language)
		}
		result = city
	case KindASN:
		var record struct {
			ASN uint   `maxminddb:"autonomous_system_number"`
			Org string `maxminddb:"autonomous_system_organization"`
		}
		if err := reader.Lookup(ip, &record); err != nil {
			m.mu.RUnlock()
			return nil, err
		}
		result = &ASN{Number: record.ASN, Org: record.Org}
	default:
		m.mu.RUnlock()
		return nil, fmt.Errorf("unknown database %s", kind)
	}
	m.mu.RUnlock()
	return result, nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for kind, reader := range m.readers {
		_ = reader.Close()
		delete(m.readers, kind)
	}
}

func firstName(names map[string]string, language string) string {
	candidates := []string{language}
	for _, separator := range []string{"-", "_"} {
		for _, candidate := range append([]string(nil), candidates...) {
			for i := 0; i < len(candidate); i++ {
				if candidate[i:i+1] == separator {
					candidates = append(candidates, candidate[:i])
					break
				}
			}
		}
	}
	for _, candidate := range candidates {
		if value := names[candidate]; value != "" {
			return value
		}
	}
	if !strings.Contains(language, "-") {
		prefix := language + "-"
		for key, value := range names {
			if strings.HasPrefix(key, prefix) && value != "" {
				return value
			}
		}
	}
	if value := names["en"]; value != "" {
		return value
	}
	for _, value := range names {
		return value
	}
	return ""
}

func FileExists(path string) bool { _, err := os.Stat(path); return err == nil }

func timePtr(value time.Time) *time.Time { return &value }
