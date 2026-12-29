# GeoIP API

[English](README.md) | **简体中文**

基于 Go 和 MaxMind GeoLite2 的 HTTP 服务，支持 IPv4、IPv6 地址的国家、城市和自治系统（ASN）查询。

## Docker

| 标签 | 功能 |
| --- | --- |
| `latest` | IP 定位、ASN 查询、缓存和 MMDB 自动更新 |
| `full` | 包含标准版功能，另支持批量查询、地名搜索、邮编查询和时区转换 |

两个镜像均支持 `linux/amd64` 和 `linux/arm64`。

```sh
docker pull selfancy/geoip-api:latest
# GitHub Container Registry
docker pull ghcr.io/selfancy/geoip-api:latest
```

## API

[Swagger UI](http://localhost:3000/doc.html?lang=zh) · [OpenAPI JSON](http://localhost:3000/openapi.json?lang=zh) · [Full 接口文档](full/README.md)

```sh
curl 'http://localhost:3000/geoip?ip=8.8.8.8&lang=zh'
```

```json
{
  "ip": "8.8.8.8",
  "country_code": "US",
  "country_name": "美国",
  "latitude": 37.751,
  "longitude": -97.822,
  "time_zone": "America/Chicago",
  "asn": 15169,
  "asn_org": "Google LLC",
  "isp": "Google LLC"
}
```

| GET 接口 | 返回内容 |
| --- | --- |
| `/geoip` | 综合查询，`isp` 使用 ASN 组织名称 |
| `/country` | 国家或地区编码及名称 |
| `/city` | 省州、城市、邮编、时区和经纬度，按实际记录返回 |
| `/asn` | 自治系统编号及组织名称 |
| `/healthz` | 服务启动时间和数据库状态 |

省略 `ip` 时，依次读取 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For` 和连接来源地址。请在反向代理处覆盖客户端传入的同名请求头。

语言优先级：`lang` → `Accept-Language` → 英文。Swagger UI 和 OpenAPI 支持 `zh` 和 `en`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址 |
| `PORT` | `3000` | 监听端口 |
| `DATA_DIR` | `./data` | MMDB 和更新元数据目录，镜像内默认为 `/app/data` |
| `TZ` | `Asia/Shanghai` | 容器时区 |
| `AUTO_UPDATE` | `true` | 自动检查 MMDB 更新 |
| `UPDATE_INTERVAL` | `0 3 * * 6` | 每周六 03:00，按容器时区执行 |
| `MAXMIND_ASN_DB_URL` | [GeoLite2-ASN](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-ASN.mmdb) | ASN 数据库下载地址 |
| `MAXMIND_CITY_DB_URL` | [GeoLite2-City](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb) | 城市数据库下载地址 |
| `MAXMIND_COUNTRY_DB_URL` | [GeoLite2-Country](https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-Country.mmdb) | 国家数据库下载地址 |
| `CACHE_ENABLED` | `true` | 启用查询缓存 |
| `CACHE_TTL` | `1h` | IP 缓存有效期 |
| `CACHE_MAX_ENTRIES` | `10000` | IP 缓存最大条目数 |
| `LOG_LEVEL` | `info` | `debug`、`info`、`warn`、`error` |

## 数据与许可

- 源码采用 [MIT 许可证](LICENSE)，不涵盖第三方数据库。
- [MaxMind GeoLite2](https://www.maxmind.com/en/geolite2/eula) 数据库来自 [P3TERX/GeoLite.mmdb](https://github.com/P3TERX/GeoLite.mmdb)。默认在启动时和定时任务中检查更新，仅在内容变化时热加载。
- `full` 镜像内置 [GeoNames](https://www.geonames.org/) 离线目录，遵循 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)，随镜像更新。
