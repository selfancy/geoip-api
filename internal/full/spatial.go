//go:build full

package full

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const (
	spatialEarthKm = 6371.0088
	spatialRadians = math.Pi / 180
)

type spatialPoint struct{ lat, lon float64 }

func spatialCoordinates(q url.Values, suffix string) (spatialPoint, error) {
	lat, err := strconv.ParseFloat(q.Get("latitude"+suffix), 64)
	if err != nil || math.IsNaN(lat) || math.Abs(lat) > 90 {
		return spatialPoint{}, fmt.Errorf("latitude%s must be between -90 and 90", suffix)
	}
	lon, err := strconv.ParseFloat(q.Get("longitude"+suffix), 64)
	if err != nil || math.IsNaN(lon) || math.Abs(lon) > 180 {
		return spatialPoint{}, fmt.Errorf("longitude%s must be between -180 and 180", suffix)
	}
	return spatialPoint{lat, lon}, nil
}

func spatialDistance(a, b spatialPoint) float64 {
	lat := math.Sin((b.lat - a.lat) * spatialRadians / 2)
	lon := math.Sin(math.Remainder(b.lon-a.lon, 360) * spatialRadians / 2)
	h := lat*lat + math.Cos(a.lat*spatialRadians)*math.Cos(b.lat*spatialRadians)*lon*lon
	return 2 * spatialEarthKm * math.Asin(math.Sqrt(min(1, h)))
}

type spatialBox struct{ south, north, west, east float64 }

func spatialBounds(p spatialPoint, km float64) []spatialBox {
	angle := km / spatialEarthKm
	span := angle / spatialRadians
	south, north := p.lat-span, p.lat+span
	// A spherical cap that touches a pole spans every longitude.
	if south <= -90 || north >= 90 {
		return []spatialBox{{max(-90, south), min(90, north), -180, 180}}
	}
	delta := math.Asin(min(1, math.Sin(angle)/math.Cos(p.lat*spatialRadians))) / spatialRadians
	west, east := p.lon-delta, p.lon+delta
	// Split at the antimeridian so each interval remains indexable.
	if west <= -180 {
		return []spatialBox{{south, north, -180, east}, {south, north, west + 360, 180}}
	}
	if east >= 180 {
		return []spatialBox{{south, north, west, 180}, {south, north, -180, east - 360}}
	}
	return []spatialBox{{south, north, west, east}}
}

type spatialHit struct {
	id int64
	km float64
}

func (s *Service) spatialHits(ctx context.Context, p spatialPoint, km float64, country, region string, tier int) ([]spatialHit, error) {
	// RTree coordinates are rounded outwards. Use the original doubles for distances.
	query := `SELECT p.id, p.latitude, p.longitude FROM spatial AS b
		CROSS JOIN places AS p ON p.id = b.id
		WHERE b.max_lat >= ? AND b.min_lat <= ? AND b.max_lon >= ? AND b.min_lon <= ? AND p.tier <= ?`
	filters := []any{tier}
	if country != "" {
		query += " AND p.country_code = ?"
		filters = append(filters, country)
	}
	if region != "" {
		query += " AND p.region_code = ?"
		filters = append(filters, region)
	}
	var hits []spatialHit
	for _, b := range spatialBounds(p, km) {
		args := append([]any{b.south, b.north, b.west, b.east}, filters...)
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			var city spatialPoint
			if err := rows.Scan(&id, &city.lat, &city.lon); err != nil {
				return nil, err
			}
			if distance := spatialDistance(p, city); distance <= km {
				hits = append(hits, spatialHit{id, distance})
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].km == hits[j].km {
			return hits[i].id < hits[j].id
		}
		return hits[i].km < hits[j].km
	})
	return hits, nil
}

// Resolve names only for the requested page, in a single query.
func (s *Service) spatialItems(ctx context.Context, hits []spatialHit, lang string, reverse bool) ([]map[string]any, error) {
	args := make([]any, 0, 2*len(hits)+1)
	for _, hit := range hits {
		args = append(args, hit.id, hit.km)
	}
	args = append(args, sql.Named("lang", lang))
	query := `WITH hits(id, km) AS (VALUES ` + strings.Repeat("(?,?),", len(hits)-1) + `(?,?))
		SELECT p.id, ` + placeName("p") + `, p.country_code, COALESCE(` + placeName("c") + `, ''),
		p.region_code, COALESCE(` + placeName("r") + `, ''), p.latitude, p.longitude, p.time_zone, h.km, p.feature_code, p.locality_type
		FROM hits h JOIN places p ON p.id=h.id ` + placeParents + ` ORDER BY h.km, p.id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]map[string]any, 0, len(hits))
	for rows.Next() {
		var id int64
		var city, country, countryName, region, regionName, tz, feature, locality string
		var lat, lon, km float64
		if err := rows.Scan(&id, &city, &country, &countryName, &region, &regionName, &lat, &lon, &tz, &km, &feature, &locality); err != nil {
			return nil, err
		}
		item := map[string]any{"country_code": country, "country_name": countryName, "region_code": region, "region_name": regionName, "latitude": lat, "longitude": lon, "time_zone": tz, "distance": km}
		item["feature_code"], item["locality_type"] = feature, locality
		if reverse {
			item["city_code"], item["city"] = id, city
		} else {
			item["code"], item["name"] = id, city
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) != len(hits) {
		return nil, fmt.Errorf("unexpected number of matching cities: %d", len(items))
	}
	return items, nil
}

func (s *Service) spatial(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.URL.Path == "/location/distance" {
		a, err := spatialCoordinates(q, "1")
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		b, err := spatialCoordinates(q, "2")
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		respond(w, 200, map[string]any{"distance": spatialDistance(a, b), "unit": "km"})
		return
	}
	tier, err := maxTier(q.Get("level"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	point, err := spatialCoordinates(q, "")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	reverse := r.URL.Path == "/location/reverse"
	page, size := 1, 1
	if !reverse {
		page, size, err = pagination(r)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	limit := 50.0
	maxRadius := 1000.0
	if reverse {
		maxRadius = math.Pi * spatialEarthKm
		limit = maxRadius
	}
	if q.Has("radius") {
		limit, err = strconv.ParseFloat(q.Get("radius"), 64)
		if err != nil || !(limit > 0 && limit <= maxRadius) {
			fail(w, 400, fmt.Sprintf("radius must be positive and at most %g km", maxRadius))
			return
		}
	}
	radius := limit
	if reverse {
		radius = min(25, limit)
	}
	country := strings.ToUpper(strings.TrimSpace(q.Get("country_code")))
	region := strings.ToUpper(strings.TrimSpace(q.Get("region_code")))
	var hits []spatialHit
	for {
		hits, err = s.spatialHits(r.Context(), point, radius, country, region, tier)
		if err != nil {
			fail(w, 500, "spatial lookup failed")
			return
		}
		// Stop expanding as soon as the circle contains a city: all points
		// beyond the circle must be farther away than the nearest hit.
		if len(hits) > 0 || radius >= limit {
			break
		}
		radius = min(radius*4, limit)
	}
	total := len(hits)
	if total == 0 || page > (total-1)/size+1 {
		if reverse {
			fail(w, 404, "no matching city found")
			return
		}
		paged(w, total, page, size, []any{})
		return
	}
	start := (page - 1) * size
	items, err := s.spatialItems(r.Context(), hits[start:min(start+size, total)], language(r), reverse)
	if err != nil {
		fail(w, 500, "city lookup failed")
		return
	}
	if reverse {
		respond(w, 200, items[0])
		return
	}
	paged(w, total, page, size, items)
}
