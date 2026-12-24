//go:build full

package full

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	langtag "golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Only trusted SQL aliases are passed to placeName. Bind the locale as :lang.
func placeName(alias string) string {
	return `COALESCE((SELECT n.name FROM names n WHERE n.place_id=` + alias + `.id AND n.lang=:lang ORDER BY n.name LIMIT 1),` + alias + `.name)`
}

const placeParents = ` LEFT JOIN places c ON c.kind='country' AND c.country_code=p.country_code
 LEFT JOIN places r ON r.id=(SELECT min(parent.id) FROM places parent WHERE parent.kind='region'
 AND parent.country_code=p.country_code AND parent.region_code=p.region_code) `

// Separate filtering from enrichment so parent names are resolved only for the current page.
type searchQuery struct {
	source, order, projection, joins string
	args                             []any
	materialize                      bool
	displayLocale                    string
}

func (q *searchQuery) bind(key string, value any) {
	q.args = append(q.args, sql.Named(key, value))
}

func (q *searchQuery) filter(column, key, value string) {
	if value != "" {
		q.source += " AND " + column + "=:" + key
		q.bind(key, value)
	}
}

func (s *Service) search(w http.ResponseWriter, r *http.Request) {
	page, size, err := pagination(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	q, err := newSearchQuery(r.URL.Path, r.URL.Query(), language(r))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	total, items, err := q.run(r.Context(), s.db, page, size)
	if err != nil {
		fail(w, 500, "database search failed")
		return
	}
	paged(w, total, page, size, items)
}

func newSearchQuery(path string, v url.Values, lang string) (searchQuery, error) {
	q := searchQuery{projection: "p.*"}
	country := strings.ToUpper(strings.TrimSpace(v.Get("country_code")))
	region := strings.ToUpper(strings.TrimSpace(v.Get("region_code")))
	keyword := strings.ToLower(strings.TrimSpace(v.Get("keyword")))
	if strings.ContainsRune(keyword, 0) || !utf8.ValidString(keyword) {
		return q, fmt.Errorf("invalid keyword")
	}
	switch path {
	case "/country/query", "/region/query", "/city/query", "/location/search":
		kind := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/query")
		if path == "/location/search" {
			kind = strings.ToLower(strings.TrimSpace(v.Get("type")))
			switch kind {
			case "", "city", "region", "country":
			default:
				return q, fmt.Errorf("type must be country, region or city")
			}
		}
		q.places(kind, keyword, country, region, lang)
		if path == "/city/query" || path == "/location/search" {
			tier, err := maxTier(v.Get("level"))
			if err != nil {
				return q, err
			}
			q.source += " AND p.tier <= :tier"
			q.bind("tier", tier)
			q.projection += ", p.feature_code, p.locality_type"
		}
		if path == "/location/search" {
			q.projection += ", CASE WHEN p.kind='city' THEN p.locality_type ELSE p.kind END AS type"
		}
		if raw := strings.TrimSpace(v.Get("city_code")); raw != "" && (path == "/city/query" || path == "/location/search") {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 1 {
				return q, fmt.Errorf("city_code must be a positive integer")
			}
			q.source += " AND p.kind='city' AND p.id=:city"
			q.bind("city", id)
		}
	case "/postal/query":
		q.source = `SELECT country_code,region_code,post_code,name,latitude,longitude,place_id FROM postal WHERE 1`
		q.bind("lang", lang)
		q.projection = `p.country_code,p.region_code,p.post_code,COALESCE((SELECT name FROM names WHERE place_id=p.place_id AND lang=:lang LIMIT 1),(SELECT name FROM names WHERE place_id=p.place_id AND lang='en' LIMIT 1),p.name) AS name,p.latitude,p.longitude`
		q.filter("country_code", "country", country)
		q.filter("region_code", "region", region)
		q.filter("post_code COLLATE NOCASE", "postal", strings.TrimSpace(v.Get("post_code")))
		q.order = "country_code,post_code,name,region_code,latitude,longitude"
		if keyword != "" {
			q.source += ` AND (post_code=:kw COLLATE NOCASE OR instr(lower(name),:kw)>0)`
			q.bind("kw", keyword)
		}
	case "/asn/query":
		q.source = `SELECT number AS asn,org AS asn_org FROM asns WHERE 1`
		q.order = "asn"
		if raw := strings.TrimSpace(v.Get("asn")); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || id == 0 {
				return q, fmt.Errorf("asn must be a positive 32-bit integer")
			}
			q.bind("asn", int64(id))
			q.source += " AND number=:asn"
		}
		if keyword != "" {
			q.source += ` AND (CAST(number AS TEXT)=:kw OR instr(lower(org),:kw)>0)`
			q.bind("kw", keyword)
		}
	case "/continent/query", "/currency/query", "/phone/query", "/language/query":
		q.reference(path, country, keyword, lang)
	default:
		return q, fmt.Errorf("unsupported search endpoint")
	}
	return q, nil
}

func (q *searchQuery) places(kind, keyword, country, region, lang string) {
	q.bind("lang", lang)
	rank := "0"
	from := "places p"
	if keyword != "" {
		q.bind("kw", keyword)
		q.bind("code", strings.ToUpper(keyword))
		// A trigram index cannot match one- or two-character strings. For small
		// country/region lists, search the names of each candidate directly.
		if kind == "country" || kind == "region" {
			rank = `CASE WHEN p.code=:code THEN 0 ELSE (SELECT min(CASE WHEN folded=:kw THEN 1 WHEN instr(folded,:kw)=1 THEN 2 ELSE 3 END) FROM names WHERE place_id=p.id AND instr(folded,:kw)>0) END`
		} else {
			match := `instr(folded,:kw)>0`
			if utf8.RuneCountInString(keyword) >= 3 {
				// Quote as a single FTS phrase; punctuation and operators are literal.
				q.bind("phrase", `"`+strings.ReplaceAll(keyword, `"`, `""`)+`"`)
				match = `rowid IN (SELECT rowid FROM names_fts WHERE names_fts MATCH :phrase) AND ` + match
			}
			from += ` JOIN (SELECT id,min(score) AS best FROM (
     SELECT id,0 AS score FROM places WHERE code=:code
     UNION ALL SELECT place_id,CASE WHEN folded=:kw THEN 1 WHEN instr(folded,:kw)=1 THEN 2 ELSE 3 END FROM names WHERE ` + match + `
    ) GROUP BY id) matched ON matched.id=p.id`
			rank = "matched.best"
		}
	}
	// Reuse the match set for the count and the page, without materializing full records.
	q.materialize = keyword != ""
	q.source = `SELECT p.id,p.population,` + rank + ` AS priority FROM ` + from + ` WHERE 1`
	q.filter("p.kind", "kind", kind)
	q.filter("p.country_code", "country", country)
	if keyword != "" && (kind == "country" || kind == "region") {
		q.source += " AND priority IS NOT NULL"
	}
	if region != "" {
		q.bind("region", region)
		if kind == "country" || kind == "" {
			q.source += ` AND (p.region_code=:region OR (p.kind='country' AND EXISTS (
    SELECT 1 FROM places sub WHERE sub.kind='region' AND sub.country_code=p.country_code AND sub.region_code=:region)))`
		} else {
			q.source += " AND p.region_code=:region"
		}
	}
	q.order = "population DESC,id"
	if keyword != "" {
		q.order = "priority," + q.order
	}
	q.joins = ` LEFT JOIN places p ON p.id=page.id ` + placeParents
	q.projection = `CASE WHEN p.kind='city' THEN p.id ELSE p.code END AS code,` + placeName("p") + ` AS name,
 CASE WHEN p.kind!='country' THEN p.country_code END AS country_code,
 CASE WHEN p.kind!='country' THEN ` + placeName("c") + ` END AS country_name,
 CASE WHEN p.kind='city' THEN p.region_code END AS region_code,
 CASE WHEN p.kind='city' THEN ` + placeName("r") + ` END AS region_name`
	q.projection += `, CASE WHEN p.kind='country' THEN COALESCE((SELECT name FROM labels WHERE kind='capital' AND code=p.country_code AND lang=:lang),p.capital) END AS capital,
 CASE WHEN p.kind='country' THEN COALESCE((SELECT name FROM labels WHERE kind='currency' AND code=p.currency_code AND lang=:lang),p.currency_name) END AS currency_name`
	for _, field := range []string{"continent_code", "iso3", "iso_numeric", "currency_code", "phone_code", "tld", "languages"} {
		q.projection += ", CASE WHEN p.kind='country' THEN p." + field + " END AS " + field
	}
}

func (q *searchQuery) reference(path, country, keyword, lang string) {
	countries := `SELECT * FROM places WHERE kind='country'`
	if country != "" {
		countries += ` AND country_code=:country`
		q.bind("country", country)
	}
	q.order = "code"
	switch path {
	case "/continent/query":
		q.source = `SELECT DISTINCT continent_code AS code, CASE continent_code WHEN 'AF' THEN 'Africa' WHEN 'AS' THEN 'Asia' WHEN 'EU' THEN 'Europe' WHEN 'NA' THEN 'North America' WHEN 'SA' THEN 'South America' WHEN 'OC' THEN 'Oceania' WHEN 'AN' THEN 'Antarctica' END AS name FROM countries WHERE continent_code!=''`
	case "/currency/query":
		q.source = `SELECT currency_code AS code,min(currency_name) AS name FROM countries WHERE currency_code!='' GROUP BY currency_code`
	case "/phone/query":
		q.source = `SELECT phone_code AS code,country_code,` + placeName("p") + ` AS country_name FROM countries p WHERE phone_code!=''`
		q.bind("lang", lang)
		q.order = "code,country_code"
	case "/language/query":
		q.displayLocale = lang
		// Resolve generic tags within the selected countries, before search and pagination.
		q.source = `WITH RECURSIVE tags(code,rest) AS (
  SELECT '',languages||',' FROM countries UNION ALL
  SELECT trim(substr(rest,1,instr(rest,',')-1)),substr(rest,instr(rest,',')+1) FROM tags WHERE rest!=''
 ), codes AS (SELECT DISTINCT code FROM tags WHERE code!=''),
 regional AS (SELECT DISTINCT lower(substr(code,1,instr(code,'-')-1)) AS base FROM codes
              WHERE code GLOB '*-[A-Za-z][A-Za-z]' OR code GLOB '*-[0-9][0-9][0-9]')
 SELECT code FROM codes WHERE instr(code,'-')>0 OR lower(code) NOT IN (SELECT base FROM regional)`
	}
	if path == "/continent/query" || path == "/currency/query" {
		q.bind("lang", lang)
		q.bind("labelKind", strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/query"))
		q.projection = `p.code,COALESCE((SELECT name FROM labels WHERE kind=:labelKind AND code=p.code AND lang=:lang),p.name) AS name`
	}
	q.source = "WITH countries AS (" + countries + ") SELECT * FROM (" + q.source + ") WHERE 1"
	if keyword != "" {
		q.bind("kw", keyword)
		q.source += " AND (code=:kw COLLATE NOCASE"
		switch path {
		case "/phone/query":
			q.source += " OR country_code=:kw COLLATE NOCASE OR country_code IN (SELECT c.country_code FROM countries c JOIN names n ON c.id=n.place_id WHERE instr(n.folded,:kw)>0)"
		case "/language/query":
			q.source += " OR instr(lower(code),:kw)>0"
		default:
			q.source += " OR instr(lower(name),:kw)>0"
		}
		q.source += ")"
	}
}

func languageName(tag langtag.Tag, locale langtag.Tag, fallback string) string {
	if n := display.Tags(locale); n != nil {
		if name := n.Name(tag); name != "" {
			base, _, _ := locale.Raw()
			if base.String() == "zh" {
				name = strings.NewReplacer(" (", "\uff08", ")", "\uff09").Replace(name)
			}
			return name
		}
	}
	return fallback
}

func (q searchQuery) run(ctx context.Context, db *sql.DB, page, size int) (int, []map[string]any, error) {
	// Count and page share a snapshot, including when the offset exceeds the total.
	alias, hint := "p", "NOT MATERIALIZED"
	if q.joins != "" {
		alias = "page"
	}
	if q.materialize {
		hint = "MATERIALIZED"
	}
	order := alias + "." + strings.ReplaceAll(q.order, ",", ","+alias+".")
	query := `WITH results AS ` + hint + ` (` + q.source + `),
 selected AS (SELECT * FROM results ORDER BY ` + q.order + ` LIMIT :size OFFSET :offset)
 SELECT totals.total,` + q.projection + ` FROM (SELECT count(*) AS total FROM results) totals
 LEFT JOIN selected ` + alias + ` ON 1 ` + q.joins + ` ORDER BY ` + order
	q.bind("size", size)
	q.bind("offset", (page-1)*size)
	rows, err := db.QueryContext(ctx, query, q.args...)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return 0, nil, err
	}
	total := 0
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	targets[0] = &total
	for i := 1; i < len(columns); i++ {
		targets[i] = &values[i]
	}
	items := make([]map[string]any, 0)
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return 0, nil, err
		}
		if values[1] == nil {
			continue
		}
		item := make(map[string]any)
		for i := 1; i < len(columns); i++ {
			value := values[i]
			if value == nil || value == "" {
				continue
			}
			if columns[i] == "languages" {
				value = strings.Split(value.(string), ",")
			}
			item[columns[i]] = value
		}
		if q.displayLocale != "" {
			code, _ := item["code"].(string)
			item["name"] = code
			if tag, parseErr := langtag.Parse(code); parseErr == nil {
				english := languageName(tag, langtag.English, code)
				item["name"] = languageName(tag, langtag.Make(q.displayLocale), english)
			}
		}
		items = append(items, item)
	}
	return total, items, rows.Err()
}
