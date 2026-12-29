# GeoIP API

**English** | [简体中文](README.zh-CN.md)

A lightweight Go HTTP API for MaxMind GeoLite2 ASN, City, and Country databases.

## Docker

| Tag | Features |
| --- | --- |
| `latest` | IP geolocation, ASN lookup, caching and automatic MMDB updates |
| `full` | All standard features plus batch lookups, place search, postal codes and time zone conversion |

Both images support `linux/amd64` and `linux/arm64`.

```sh
docker pull selfancy/geoip-api:latest
# GitHub Container Registry
docker pull ghcr.io/selfancy/geoip-api:latest
```

## API

[Swagger UI](http://localhost:3000/doc.html) · [OpenAPI JSON](http://localhost:3000/openapi.json) · [Full API reference](full/README.md)

```sh
curl 'http://localhost:3000/geoip?ip=8.8.8.8&lang=en'
```

```json
{
  "ip": "8.8.8.8",
  "country_code": "US",
  "country_name": "United States",
  "latitude": 37.751,
  "longitude": -97.822,
  "time_zone": "America/Chicago",
  "asn": 15169,
  "asn_org": "Google LLC",
  "isp": "Google LLC"
}
```

| GET | Returns |
| --- | --- |
| `/geoip` | Combined lookup. `isp` is the ASN organization name. |
| `/country` | Country code and name |
| `/city` | Region, city, postal code, time zone and coordinates when available |
| `/asn` | Autonomous system number and organization |
| `/healthz` | Service start time and database status |

Omit `ip` to use the caller's address. The service checks `CF-Connecting-IP`, `X-Real-IP`, `X-Forwarded-For`, then the connection address. Configure your proxy to overwrite untrusted headers.

`lang` overrides `Accept-Language`. The fallback is English. Swagger UI and OpenAPI support `en` and `zh`.

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | Listen address |
| `PORT` | `3000` | Listen port |
| `DATA_DIR` | `./data` | Database directory |
| `TZ` | `Asia/Shanghai` | Container timezone |
| `AUTO_UPDATE` | `true` | Enable automatic updates |
| `UPDATE_INTERVAL` | `0 3 * * 6` | Cron schedule; every Saturday at 03:00 |
| `MAXMIND_ASN_DB_URL` | [GeoLite2-ASN](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-ASN.mmdb) | ASN database URL |
| `MAXMIND_CITY_DB_URL` | [GeoLite2-City](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb) | City database URL |
| `MAXMIND_COUNTRY_DB_URL` | [GeoLite2-Country](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-Country.mmdb) | Country database URL |
| `CACHE_ENABLED` | `true` | Enable IP cache |
| `CACHE_TTL` | `1h` | Cache lifetime |
| `CACHE_MAX_ENTRIES` | `10000` | Maximum cache entries |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |

## Data and license

- [MIT](LICENSE) covers the source code, not the databases.
- [MaxMind GeoLite2](https://www.maxmind.com/en/geolite2/eula) files come from [P3TERX/GeoLite.mmdb](https://github.com/P3TERX/GeoLite.mmdb). By default, the service checks for changes at startup and on schedule, then reloads changed files without a restart.
- The `full` image includes an offline [GeoNames](https://www.geonames.org/) catalog ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)). Update the image to refresh the catalog.
