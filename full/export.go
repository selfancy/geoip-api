//go:build full

// Command export derives ASN names and subdivision codes from the bundled MMDBs.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/oschwald/maxminddb-golang"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: export MMDB_DIR OUTPUT_DIR")
	}
	for kind, filename := range map[string]string{"City": "region.tsv", "ASN": "asn.tsv"} {
		if err := export(kind, filepath.Join(os.Args[1], "GeoLite2-"+kind+".mmdb"), filepath.Join(os.Args[2], filename)); err != nil {
			log.Fatal(err)
		}
	}
}

func export(kind, src, dst string) (err error) {
	reader, err := maxminddb.Open(src)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	entries := make(map[uint]string)
	networks := reader.Networks(maxminddb.SkipAliasedNetworks)
	for networks.Next() {
		if kind == "ASN" {
			var rec struct {
				Number uint   `maxminddb:"autonomous_system_number"`
				Org    string `maxminddb:"autonomous_system_organization"`
			}
			if _, err := networks.Network(&rec); err != nil {
				return err
			}
			if rec.Number != 0 && rec.Org != "" {
				entries[rec.Number] = strings.Join(strings.Fields(rec.Org), " ")
			}
		} else {
			var rec struct {
				Regions []struct {
					ID   uint   `maxminddb:"geoname_id"`
					Code string `maxminddb:"iso_code"`
				} `maxminddb:"subdivisions"`
			}
			if _, err := networks.Network(&rec); err != nil {
				return err
			}
			if len(rec.Regions) > 0 {
				region := rec.Regions[0]
				if region.ID != 0 && region.Code != "" {
					entries[region.ID] = region.Code
				}
			}
		}
	}
	if err := networks.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("no entries in %s", src)
	}
	ids := make([]uint, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	w := bufio.NewWriter(f)
	for _, id := range ids {
		if _, err := fmt.Fprintf(w, "%d\t%s\n", id, entries[id]); err != nil {
			return err
		}
	}
	return w.Flush()
}
