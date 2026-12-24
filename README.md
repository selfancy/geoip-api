# GeoIP API

**English** | [简体中文](README.zh-CN.md)

A lightweight Go HTTP API for MaxMind GeoLite2 ASN, City, and Country databases.

## Database source

The default database files are downloaded from:

<https://github.com/P3TERX/GeoLite.mmdb>

The database files are distributed by that repository. Check its license and update policy before using them.

## Images

Use `latest` for IP lookups. The optional [full edition](full/README.md) adds a searchable offline catalog, nearby cities, batch lookups and time zone conversion.

Docker Hub:

```bash
docker pull selfancy/geoip-api:latest
docker run -d --name geoip-api \
  -p 3000:3000 \
  selfancy/geoip-api:latest
```

GitHub Container Registry:

```bash
docker pull ghcr.io/selfancy/geoip-api:latest
docker run -d --name geoip-api \
  -p 3000:3000 \
  ghcr.io/selfancy/geoip-api:latest
```

The default service address is `http://127.0.0.1:3000`.

```bash
curl 'http://127.0.0.1:3000/geoip?ip=8.8.8.8'
```

## Interactive documentation

| Format | English | Chinese |
| --- | --- | --- |
| Swagger UI | [English](http://127.0.0.1:3000/doc.html?lang=en) | [中文](http://127.0.0.1:3000/doc.html?lang=zh) |
| OpenAPI JSON | [English](http://127.0.0.1:3000/openapi.json?lang=en) | [中文](http://127.0.0.1:3000/openapi.json?lang=zh) |

Swagger UI and OpenAPI follow the browser's `Accept-Language` preference for Chinese or English, defaulting to English. Use the language switch or `?lang=zh` / `?lang=en` to override it. This does not change lookup results. `/openai.json` is an alias for `/openapi.json`.

## Configuration

Configuration is read from `.env` or the container environment.

| Variable | Default | Description |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | Listen address |
| `PORT` | `3000` | Listen port |
| `DATA_DIR` | `./data` | Database directory |
| `TZ` | `Asia/Shanghai` | Container timezone |
| `AUTO_UPDATE` | `true` | Enable automatic updates |
| `UPDATE_INTERVAL` | `0 3 * * 6` | Cron schedule; every Saturday at 03:00 |
| `MAXMIND_ASN_DB_URL` | P3TERX ASN URL | ASN database URL |
| `MAXMIND_CITY_DB_URL` | P3TERX City URL | City database URL |
| `MAXMIND_COUNTRY_DB_URL` | P3TERX Country URL | Country database URL |
| `CACHE_ENABLED` | `true` | Enable IP cache |
| `CACHE_TTL` | `1h` | Cache lifetime |
| `CACHE_MAX_ENTRIES` | `10000` | Maximum cache entries |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |

The default URLs are:

```dotenv
MAXMIND_ASN_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-ASN.mmdb
MAXMIND_CITY_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb
MAXMIND_COUNTRY_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-Country.mmdb
```

## API

### `GET /healthz`

Returns service status and database load information.

```bash
curl http://127.0.0.1:3000/healthz
```

### `GET /geoip?ip=<IP>`

Returns available fields from the loaded databases. `isp` uses the ASN organization name. Omit `ip` on any IP lookup to use `CF-Connecting-IP`, `X-Real-IP`, the first valid `X-Forwarded-For` address, or the connection address, in that order. Configure your proxy to overwrite untrusted headers.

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

### Type-specific endpoints

- `GET /country?ip=<IP>`
- `GET /city?ip=<IP>`
- `GET /asn?ip=<IP>`

Each endpoint queries only its corresponding database and returns only available fields.

### Language

Use the `lang` query parameter or the `Accept-Language` header. The default is English.

```bash
curl 'http://127.0.0.1:3000/geoip?ip=8.8.8.8&lang=zh'
curl -H 'Accept-Language: zh' 'http://127.0.0.1:3000/geoip?ip=8.8.8.8'
```

Examples include `en`, `zh`, `zh-CN`, `ja`, `fr`, `de`, `es`, `pt-BR` and `ru`. Available translations vary by record.

### Full edition

Use the `full` tag in either registry. The `geoip-full` service in both Compose files uses host port `3001` by default (`FULL_PORT`).

| Endpoints | Purpose |
| --- | --- |
| `/country/query`, `/region/query`, `/city/query`, `/location/search` | Filter places by code or keyword |
| `/city/nearby`, `/location/reverse`, `/location/distance` | Find nearby cities or calculate distances in kilometers |
| `/ip`, `/ip/info`, `/ip/network`, `/region`, `POST /geoip/batch` | IP details, network prefix, region and up to 100 IPs per batch |
| `/timezone`, `/timezone/query`, `/timezone/convert` | Local time, time zones and conversions |
| `/postal/query`, `/asn/query`, `/continent/query`, `/phone/query`, `/currency/query`, `/language/query` | Reference data |

Lists return `total`, `page`, `page_size` and `items`. Defaults: page 1, 100 items, maximum 500. For city and location searches, `level=city` returns major cities, `town` includes towns and `all` includes every recorded locality. Reverse lookups find the nearest city, not administrative boundaries.

```bash
curl 'http://127.0.0.1:3001/city/query?country_code=CN&keyword=Shanghai&lang=en'
curl 'http://127.0.0.1:3001/location/search?keyword=Changsha&level=all'
```

The offline catalog is refreshed with the Full image. It uses [GeoNames](https://www.geonames.org/) data under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). See the [Full API reference](full/README.md).

## Database updates

When `AUTO_UPDATE=true`, the service checks for updates at startup and according to `UPDATE_INTERVAL`.

A database is replaced only when its content changes:

- Uses `ETag` and `Last-Modified` when available.
- Handles `304 Not Modified` without downloading again.
- Compares the extracted MMDB SHA-256 before replacement.
- Validates the MMDB before loading it.
- Keeps the previous database when an update fails.

Update metadata is stored in `DATA_DIR`.

## License

The GeoIP API source code is licensed under the [MIT License](./LICENSE).
You may use, modify, and distribute the code, including for commercial purposes, as long as you retain the copyright and license notices. The software is provided without warranty.

The MIT License does not cover the GeoLite2 databases. Their use is subject to [MaxMind's GeoLite2 license terms](https://www.maxmind.com/en/geolite2/eula).
