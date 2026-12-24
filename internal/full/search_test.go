//go:build full

package full

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	_ "modernc.org/sqlite"
)

func searchFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	_, err = db.Exec(`
 CREATE TABLE places(id INTEGER PRIMARY KEY,kind TEXT,code TEXT,country_code TEXT,region_code TEXT,name TEXT,population INTEGER,continent_code TEXT,iso3 TEXT,iso_numeric TEXT,capital TEXT,currency_code TEXT,currency_name TEXT,phone_code TEXT,tld TEXT,languages TEXT);
 ALTER TABLE places ADD COLUMN tier INTEGER DEFAULT 0;
 ALTER TABLE places ADD COLUMN feature_code TEXT DEFAULT '';
 ALTER TABLE places ADD COLUMN locality_type TEXT DEFAULT 'city';
 CREATE TABLE names(place_id INTEGER,lang TEXT,name TEXT,folded TEXT, PRIMARY KEY(place_id,lang,name));
 CREATE TABLE postal(country_code TEXT,post_code TEXT,name TEXT,region_code TEXT,latitude REAL,longitude REAL,place_id INTEGER);
 CREATE TABLE labels(kind TEXT,code TEXT,lang TEXT,name TEXT);
 INSERT INTO labels VALUES('currency','USD','fr','dollar des États-Unis'),('continent','NA','fr','Amérique du Nord');
 CREATE TABLE asns(number INTEGER PRIMARY KEY,org TEXT);
 INSERT INTO places(id,kind,code,country_code,region_code,name,population) VALUES
 (1,'country','US','US','','United States',200),(2,'country','CN','CN','','China',300),
 (3,'region','CA','US','CA','California',10),(4,'region','SH','CN','SH','Shanghai',20),
 (5,'city','5','US','CA','San Diego',80),(6,'city','6','US','CA','San',50),
 (7,'city','7','CN','SH','Shanghai',100),(8,'city','8','US','CA','Pleasant',120);
 UPDATE places SET currency_code='USD',currency_name='Dollar',continent_code='NA',languages='en,es',phone_code='+1' WHERE id=1;
 INSERT INTO names SELECT id,'en',name,lower(name) FROM places;
 INSERT INTO names VALUES(1,'pt-BR','Estados Unidos','estados unidos'),(2,'zh-CN','China ZH','china zh'),(4,'zh-CN','Shanghai ZH','shanghai zh'),(7,'zh-CN',char(19978,28023),char(19978,28023)),(5,'es','San Diego','san diego');
 CREATE VIRTUAL TABLE names_fts USING fts5(folded,content='names',content_rowid='rowid',tokenize='trigram');
 INSERT INTO names_fts(names_fts) VALUES('rebuild');
 INSERT INTO postal VALUES ('US','00123','San Diego','CA',0.0,-117.1,5);
 INSERT INTO asns VALUES(15169,'Google LLC');`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSearchFilters(t *testing.T) {
	db := searchFixture(t)
	for _, tc := range []struct {
		path, filter, lang, field string
		want                      []any
	}{
		{"country/query", "region_code=ca", "pt-BR", "name", []any{"Estados Unidos"}},
		{"country/query", "country_code=CN&region_code=CA", "en", "code", nil},
		{"country/query", "keyword=usa", "en", "code", nil},
		{"country/query", "keyword=estados", "en", "languages", []any{[]string{"en", "es"}}},
		{"region/query", "region_code=ca&country_code=us", "en", "name", []any{"California"}},
		{"region/query", "keyword=sh", "zh-CN", "name", []any{"Shanghai ZH"}},
		{"city/query", "keyword=sAn", "en", "code", []any{int64(6), int64(5), int64(8)}},
		{"city/query", "keyword=%E4%B8%8A%E6%B5%B7", "en", "name", []any{"Shanghai"}},
		{"city/query", "city_code=7&keyword=hang", "zh-CN", "country_name", []any{"China ZH"}},
		{"city/query", "keyword=7", "zh-CN", "region_name", []any{"Shanghai ZH"}},
		{"city/query", "keyword=%22%20OR%20%2A", "en", "code", nil},
		{"location/search", "keyword=Shanghai", "en", "type", []any{"city", "region"}},
		{"location/search", "type=region&keyword=Shanghai", "en", "code", []any{"SH"}},
		{"postal/query", "country_code=US&post_code=00123&keyword=diego", "en", "latitude", []any{float64(0)}},
		{"asn/query", "asn=15169&keyword=google", "en", "asn_org", []any{"Google LLC"}},
		{"continent/query", "keyword=North", "en", "code", []any{"NA"}},
		{"currency/query", "country_code=US&keyword=dollar", "en", "code", []any{"USD"}},
		{"currency/query", "country_code=US", "fr", "name", []any{"dollar des États-Unis"}},
		{"country/query", "country_code=US", "fr", "currency_name", []any{"dollar des États-Unis"}},
		{"continent/query", "country_code=US", "fr", "name", []any{"Amérique du Nord"}},
		{"language/query", "country_code=US", "en", "code", []any{"en", "es"}},
		{"phone/query", "keyword=us", "en", "code", []any{"+1"}},
	} {
		t.Run(tc.path+"?"+tc.filter, func(t *testing.T) {
			args, err := url.ParseQuery(tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			q, err := newSearchQuery("/"+tc.path, args, tc.lang)
			if err != nil {
				t.Fatal(err)
			}
			total, items, err := q.run(context.Background(), db, 1, 100)
			if err != nil {
				t.Fatal(err)
			}
			var got []any
			for _, item := range items {
				got = append(got, item[tc.field])
			}
			if !reflect.DeepEqual(got, tc.want) || total != len(tc.want) || items == nil {
				t.Fatalf("got %v total %d, want %v", items, total, tc.want)
			}
		})
	}
}

func TestLocalityLevels(t *testing.T) {
	db := searchFixture(t)
	if _, err := db.Exec(`UPDATE places SET tier=1,locality_type='town' WHERE id=6;
 UPDATE places SET tier=2,locality_type='subdistrict' WHERE id=8`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/city/query", "/location/search"} {
		for level, want := range map[string]int{"": 1, "city": 1, "town": 2, "all": 3} {
			q, err := newSearchQuery(path, url.Values{"level": {level}, "keyword": {"san"}}, "en")
			if err != nil {
				t.Fatal(err)
			}
			total, items, err := q.run(context.Background(), db, 1, 1)
			if err != nil || total != want || len(items) != 1 {
				t.Fatalf("%s %q: %d %v %v", path, level, total, items, err)
			}
		}
		if _, err := newSearchQuery(path, url.Values{"level": {"invalid"}}, "en"); err == nil {
			t.Fatal("invalid level accepted")
		}
	}
}

func TestLanguageVariants(t *testing.T) {
	db := searchFixture(t)
	if _, err := db.Exec(`UPDATE places SET languages='zh,zh-CN,zh-TW' WHERE id=2; UPDATE places SET languages='zh,en' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		country, lang, code, name string
		total                     int
	}{
		{"", "en", "zh-CN", "Chinese (China)", 2},
		{"CN", "zh-CN", "zh-CN", "\u4e2d\u6587\uff08\u4e2d\u56fd\uff09", 2},
		{"US", "en", "zh", "Chinese", 1},
	} {
		q, err := newSearchQuery("/language/query", url.Values{"keyword": {"ZH"}, "country_code": {tc.country}}, tc.lang)
		if err != nil {
			t.Fatal(err)
		}
		total, items, err := q.run(context.Background(), db, 1, 1)
		if err != nil || total != tc.total || len(items) != 1 || items[0]["code"] != tc.code || items[0]["name"] != tc.name || len(items[0]) != 2 {
			t.Fatalf("%+v: %d %v %v", tc, total, items, err)
		}
	}
	s := Service{db: db}
	for _, tc := range []struct{ query, header, want string }{
		{"", "", "Chinese (China)"},
		{"", "zh-CN,en;q=0.9", "\u4e2d\u6587\uff08\u4e2d\u56fd\uff09"},
		{"&lang=en", "zh-CN", "Chinese (China)"},
	} {
		r := httptest.NewRequest("GET", "/language/query?keyword=zh-CN"+tc.query, nil)
		r.Header.Set("Accept-Language", tc.header)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		var result struct{ Items []map[string]string }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Items) != 1 || result.Items[0]["name"] != tc.want || len(result.Items[0]) != 2 {
			t.Fatalf("%+v: %s", tc, w.Body)
		}
	}
}

func TestSearchPagination(t *testing.T) {
	db := searchFixture(t)
	q, err := newSearchQuery("/city/query", nil, "en")
	if err != nil {
		t.Fatal(err)
	}
	for page, want := range []int{2, 2, 0} {
		total, items, err := q.run(context.Background(), db, page+1, 2)
		if err != nil || total != 4 || len(items) != want || items == nil {
			t.Fatalf("page %d: total=%d items=%v err=%v", page+1, total, items, err)
		}
	}
	if _, err := newSearchQuery("/city/query", url.Values{"city_code": {"oops"}}, "en"); err == nil {
		t.Fatal("expected invalid city_code error")
	}
}

func TestSearchHTTP(t *testing.T) {
	s := Service{db: searchFixture(t)}
	for _, test := range []struct {
		url    string
		status int
	}{
		{"/country/query", 200}, {"/city/query?city_code=7&lang=zh", 200},
		{"/city/query?city_code=-1", 400}, {"/region/query?page_size=501", 400},
		{"/location/search?type=invalid", 400}, {"/asn/query?asn=abc", 400},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", test.url, nil))
		if w.Code != test.status {
			t.Fatalf("%s: %d %s", test.url, w.Code, w.Body)
		}
		if w.Code != 200 {
			continue
		}
		var body struct {
			Page  int
			Size  int `json:"page_size"`
			Items []map[string]any
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Page != 1 || body.Size != 100 || len(body.Items) == 0 {
			t.Fatalf("unexpected page: %s", w.Body)
		}
		if body.Items[0]["code"] == float64(7) && body.Items[0]["name"] != "\u4e0a\u6d77" {
			t.Fatalf("unexpected translation: %s", w.Body)
		}
	}
}
