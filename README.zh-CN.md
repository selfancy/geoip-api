# GeoIP API

[English](README.md) | **简体中文**

基于 Go 和 MaxMind GeoLite2 的 HTTP 服务，支持 IPv4、IPv6 地址的国家、城市和自治系统（ASN）查询。

## 镜像

- `latest`：IP 查询、缓存和数据库自动更新。
- `full`：包含标准版功能，另提供离线地名搜索、附近城市、批量 IP 查询和时区转换。

两个版本均支持 `linux/amd64` 和 `linux/arm64`。选择一个镜像仓库即可，使用完整版时将标签 `latest` 改成 `full`。

**Docker Hub**

```bash
docker pull selfancy/geoip-api:latest
docker run -d --name geoip-api \
  -p 3000:3000 \
  selfancy/geoip-api:latest
```

**GitHub Container Registry**

```bash
docker pull ghcr.io/selfancy/geoip-api:latest
docker run -d --name geoip-api \
  -p 3000:3000 \
  ghcr.io/selfancy/geoip-api:latest
```

## 接口文档

| 格式 | 中文 | English |
| --- | --- | --- |
| Swagger UI | [中文](http://127.0.0.1:3000/doc.html?lang=zh) | [English](http://127.0.0.1:3000/doc.html?lang=en) |
| OpenAPI JSON | [中文](http://127.0.0.1:3000/openapi.json?lang=zh) | [English](http://127.0.0.1:3000/openapi.json?lang=en) |

Swagger 和 OpenAPI 文档按浏览器的 `Accept-Language` 偏好选择中文或英文，未匹配时默认英文。可通过页面顶部按钮或 `?lang=zh`、`?lang=en` 手动切换。`/openai.json` 是 `/openapi.json` 的兼容路径。文档语言不影响查询结果的语言。

## IP 查询

```bash
curl 'http://127.0.0.1:3000/geoip?ip=8.8.8.8&lang=zh'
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

| GET 接口 | 说明 |
| --- | --- |
| `/geoip` | 综合查询，结果取决于数据库记录；`isp` 使用 ASN 组织名称 |
| `/country` | 国家或地区编码及名称 |
| `/city` | 省州、城市、邮编、时区及经纬度 |
| `/asn` | 自治系统编号及组织名称 |
| `/healthz` | 服务启动时间、各数据库的加载状态及更新时间 |

省略 `ip` 时，依次读取 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For` 中第一个有效 IP 和连接来源地址。请在反向代理处覆盖客户端传入的同名请求头，避免来源地址被伪造。

查询结果优先使用 `lang`，其次读取 `Accept-Language`，默认英文。地名支持 `zh`、`zh-CN`、`en`、`de`、`es`、`fr`、`ja`、`pt-BR`、`ru` 等，译名取决于数据源。

## Full 扩展接口

两份 Compose 配置中的 `geoip-full` 服务默认使用宿主机端口 `3001`，可通过 `FULL_PORT` 修改。除批量查询外，下列接口均使用 GET。

| 接口 | 用途 |
| --- | --- |
| `/country/query`、`/region/query`、`/city/query` | 国家、省州、城市列表，支持编码和关键词筛选 |
| `/location/search` | 跨国家、地区和城市搜索地名 |
| `/city/nearby`、`/location/reverse`、`/location/distance` | 附近城市、最近城市反查、两点球面距离（公里） |
| `/ip`、`/ip/info`、`/ip/network`、`/region` | 来源 IP、地址类型、网络前缀和省州 |
| `POST /geoip/batch` | 每次查询 1 至 100 个 IP，按输入顺序返回 |
| `/timezone`、`/timezone/query`、`/timezone/convert` | 当地时间、时区列表和时区转换 |
| `/postal/query`、`/asn/query`、`/continent/query` | 邮编、自治系统和大洲 |
| `/phone/query`、`/currency/query`、`/language/query` | 国际电话区号、货币和语言 |

```bash
curl 'http://127.0.0.1:3001/city/query?country_code=CN&keyword=Shanghai&lang=zh'
curl 'http://127.0.0.1:3001/location/search?keyword=Changsha&level=all'
```

列表返回 `total`、`page`、`page_size` 和 `items`。默认从第 1 页开始，每页 100 条，最多 500 条。关键词与显示语言相互独立。

城市查询、地名搜索、附近城市和最近城市反查支持 `level`：`city`（默认）仅查主要城市，`town` 包含乡镇，`all` 包含所有收录的聚居地。反查按距离匹配，不判断行政区边界。更多参数见 [Full 接口说明（英文）](full/README.md)。

## 环境变量

通过 `.env` 或容器环境变量配置。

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

## 数据来源与更新

MaxMind GeoLite2 数据库默认来自 [P3TERX/GeoLite.mmdb](https://github.com/P3TERX/GeoLite.mmdb)。开启自动更新后，服务在启动时及定时任务中检查更新。优先使用 `ETag` 和 `Last-Modified`，下载后校验 MMDB 并比较 SHA-256，仅在内容变化时替换和重新加载。

Full 的离线目录使用 [GeoNames](https://www.geonames.org/) 数据，遵循 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)，随 Full 镜像更新，不随 MMDB 定时任务更新。

## 许可证

项目源码采用 [MIT 许可证](LICENSE)，允许使用、修改、分发和商用，须保留版权及许可声明。软件不提供担保。

MIT 许可证不涵盖第三方数据库。GeoLite2 数据的使用须遵守 [MaxMind 许可条款](https://www.maxmind.com/en/geolite2/eula)。
