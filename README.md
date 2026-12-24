# GeoIP API

A lightweight Go HTTP API for MaxMind GeoLite2 ASN, City, and Country databases.

## Database source

The default database files are downloaded from:

<https://github.com/P3TERX/GeoLite.mmdb>

The database files are distributed by that repository. Check its license and update policy before using them.

## Images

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

Swagger UI:

```text
http://127.0.0.1:3000/doc.html
```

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

Returns all available fields from the loaded databases. Fields without data are omitted.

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

Supported examples include `en`, `zh`, `zh-CN`, `ja`, and `ko`.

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
