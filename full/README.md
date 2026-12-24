# GeoIP API — full edition

`selfancy/geoip-api:full` and `ghcr.io/selfancy/geoip-api:full` target Linux AMD64 and ARM64. The `latest` edition does not include the catalog or these additional endpoints.

## Examples

```sh
curl 'http://localhost:3000/country/query?region_code=CA'
curl 'http://localhost:3000/region/query?country_code=US&keyword=Calif'
curl 'http://localhost:3000/city/query?keyword=Shanghai&lang=zh&page_size=10'
curl 'http://localhost:3000/city/query?city_code=1796236'
curl 'http://localhost:3000/city/nearby?latitude=31.23&longitude=121.47&radius=50'
curl -H 'Content-Type: application/json' -d '{"ips":["8.8.8.8","1.1.1.1"],"lang":"en"}' http://localhost:3000/geoip/batch
```

Both Compose files map host port `3001` (`FULL_PORT`) to container port `3000` for `geoip-full`. Swagger UI is at `/doc.html`.

## Directory

All translated names follow `lang` → `Accept-Language` → English. Batch requests also accept `lang` in the JSON body when the URL omits it. Capital and postal names use catalog translations only for unambiguous matches; otherwise the source label is retained. Identifiers, time zone IDs and ASN organization names are not translated. Currency and continent labels come from Unicode CLDR via Babel.

List responses contain `total`, `page`, `page_size`, and `items`. The default is page 1 with 100 results (maximum 500). No matches returns an empty array in `items`.

| GET | Filters and behavior |
| --- | --- |
| `/country/query` | `country_code`, `region_code`, `keyword`, `lang`. A region code finds all matching countries. |
| `/region/query` | Same filters. Region codes are not globally unique. |
| `/city/query` | Same filters plus numeric `city_code` (GeoNames ID). |
| `/location/search` | Combined search; optional `type=country`, `region` or `city`. |
| `/postal/query` | `post_code`, `country_code`, `region_code`, `keyword`. Keep postal codes as strings. |
| `/asn/query` | `asn` or `keyword` for a number or organization. |
| `/continent/query`, `/currency/query`, `/phone/query`, `/language/query` | `country_code` and `keyword`. Country metadata, not dialing or currency validation. |

Country, region and city filters are optional and combined with AND. `keyword` matches exact codes and substrings of indexed names across languages. `lang` controls display only, followed by `Accept-Language` and English. Available translations vary (`de`, `en`, `es`, `fr`, `ja`, `pt-BR`, `ru`, `zh-CN`). Region codes use MaxMind subdivision mappings where available and GeoNames codes otherwise. `GN-` disambiguates conflicting fallback codes.

`/language/query?keyword=zh&lang=en` returns `code` and `name`. The display language comes from `lang`, then `Accept-Language`, then English. The keyword only filters codes. A generic tag is hidden when the selected countries include a regional variant of that language. Filtering takes place before pagination.

### Locality levels

`/city/query`, `/location/search`, `/city/nearby` and `/location/reverse` accept `level`. Filtering happens before counts, pagination and nearest-city selection. Country and region matches are unaffected.

- `city` (default): capitals and first- and second-level seats. In China, the catalog also uses full city names to fill gaps in prefecture coverage. Elsewhere, populated places and lower-level seats with at least 50,000 residents are included.
- `town`: also include towns and townships, or smaller populated places and seats outside China.
- `all`: include every locality in the snapshot, including districts and villages. Use this for unrestricted ID lookups.

`feature_code` is the original GeoNames classification. `locality_type` is a search hint, not an official administrative designation. Chinese results prefer attested full names while keeping short names searchable. Coverage depends on the source data.

## Other endpoints

| Method and path | Description |
| --- | --- |
| `GET /ip`, `/ip/info`, `/ip/network` | Address (`format=text` for plain text), IP properties, or matching CIDR (`database=asn`, `country` or `city`). |
| `GET /region`, `/timezone` | Region or current local time for an IP. Omit `ip` to use the request address. Only trust forwarding headers set by your proxy. |
| `POST /geoip/batch` | 1–100 valid addresses per JSON request. Results preserve input order. |
| `GET /timezone/query` | Filter IANA zones by `country_code` or `keyword`. |
| `GET /timezone/convert` | `from`, `to` (IANA zones) and `time` (`YYYY-MM-DD HH:mm:ss`). |
| `GET /city/nearby` | `latitude`, `longitude`, optional `radius` in km (default 50, maximum 1000), `country_code`, `region_code`, `lang` and pagination. |
| `GET /location/reverse` | Nearest catalog city, not an administrative boundary or street address. Same coordinates and filters, unlimited radius by default. |
| `GET /location/distance` | Great-circle distance in km between `latitude1`, `longitude1` and `latitude2`, `longitude2`. |

`/geoip` and `/city` also return `city_code` when available. Not every MaxMind ID occurs in the `cities1000` dataset.

## Data

The read-only catalog (`CATALOG_PATH`, default `/app/catalog.db`) is refreshed by replacing the full image, not by runtime MMDB updates. Its ASN directory is a build-time snapshot. Keep writable MMDB files in `/app/data`. `CACHE_ENABLED` also controls a separate catalog cache (30 minutes, 1,000 entries, up to 64 KiB per response).

The catalog filters, translates and indexes [GeoNames geographic and postal data](https://www.geonames.org/) under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Postal coverage varies by country. This product includes GeoLite2 data created by [MaxMind](https://www.maxmind.com/), distributed via [P3TERX/GeoLite.mmdb](https://github.com/P3TERX/GeoLite.mmdb). The code license does not cover these datasets.
