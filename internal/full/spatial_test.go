//go:build full

package full

import (
	"database/sql"
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"
)

func TestSpatialQueries(t *testing.T) {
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
CREATE TABLE places(id INTEGER PRIMARY KEY,kind TEXT,code TEXT,country_code TEXT,region_code TEXT,name TEXT,latitude REAL,longitude REAL,time_zone TEXT);
CREATE TABLE names(place_id INTEGER,lang TEXT,name TEXT, folded TEXT);
CREATE VIRTUAL TABLE spatial USING rtree(id,min_lat,max_lat,min_lon,max_lon);
INSERT INTO places VALUES
(1,'country','ZZ','ZZ','','Country',NULL,NULL,''),
(2,'region','R','ZZ','R','Region',NULL,NULL,''),
(3,'city','3','ZZ','R','West',0,-179.9,'UTC'),
(4,'city','4','YY','','East',0,179.95,'UTC'),
(5,'city','5','YY','','Corner',0.2,179.8,'UTC'),
(6,'city','6','YY','','Polar',89.99,180,'UTC');
ALTER TABLE places ADD COLUMN tier INTEGER DEFAULT 0;
ALTER TABLE places ADD COLUMN feature_code TEXT DEFAULT 'PPLA';
ALTER TABLE places ADD COLUMN locality_type TEXT DEFAULT 'city';
INSERT INTO names VALUES (3,'fr','Ouest','ouest'),(1,'fr','Pays','pays');
INSERT INTO spatial SELECT id,latitude,latitude,longitude,longitude FROM places WHERE kind='city';`)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{db: db}
	get := func(path string, status int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		s.spatial(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d: %s", path, w.Code, w.Body.String())
		}
		var result map[string]any
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	// The corner of the bounding box is outside the circle.
	list := get("/city/nearby?latitude=0&longitude=180&radius=25&page=2&page_size=1&lang=fr", 200)
	items := list["items"].([]any)
	if list["total"] != float64(2) || len(items) != 1 || items[0].(map[string]any)["name"] != "Ouest" {
		t.Fatal(list)
	}
	list = get("/city/nearby?latitude=0&longitude=-180&radius=25&country_code=zz&region_code=r", 200)
	if list["total"] != float64(1) {
		t.Fatal(list)
	}
	list = get("/city/nearby?latitude=0&longitude=180&radius=25&page=9", 200)
	if len(list["items"].([]any)) != 0 {
		t.Fatal(list)
	}
	rev := get("/location/reverse?latitude=0&longitude=170&country_code=ZZ&lang=fr", 200)
	if rev["city"] != "Ouest" || rev["country_name"] != "Pays" || rev["region_name"] != "Region" {
		t.Fatal(rev)
	}
	polar := get("/location/reverse?latitude=89.99&longitude=0&radius=3", 200)
	if polar["city"] != "Polar" {
		t.Fatal(polar)
	}
	get("/location/reverse?latitude=0&longitude=170&radius=1", 404)
	if _, err := db.Exec(`UPDATE places SET tier=1,locality_type='town' WHERE id=4`); err != nil {
		t.Fatal(err)
	}
	for level, want := range map[string]string{"city": "West", "town": "East", "all": "East"} {
		result := get("/location/reverse?latitude=0&longitude=180&level="+level, 200)
		if result["city"] != want {
			t.Fatal(result)
		}
	}
	get("/city/nearby?latitude=0&longitude=180&level=bad", 400)
	d := get("/location/distance?latitude1=0&longitude1=179&latitude2=0&longitude2=-179", 200)
	if math.Abs(d["distance"].(float64)-222.39) > 0.01 || d["unit"] != "km" {
		t.Fatal(d)
	}
	for _, path := range []string{"/city/nearby?latitude=NaN&longitude=0", "/city/nearby?latitude=0&longitude=0&radius=1001", "/city/nearby?latitude=0&longitude=0&page=0", "/location/reverse?latitude=0&longitude=181", "/location/reverse?latitude=0&longitude=0&radius=NaN", "/location/distance?latitude1=0&longitude1=0"} {
		get(path, 400)
	}
}
