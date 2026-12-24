package httpapi

import (
	"embed"
	"html/template"
	"net/http"
	"strings"

	"golang.org/x/text/language"
)

//go:embed docs.html
var docsFS embed.FS
var docsPage = template.Must(template.ParseFS(docsFS, "docs.html"))

// Select the documentation language independently of API request parameters.
func docLanguage(w http.ResponseWriter, r *http.Request) string {
	lang := "en"
	value := strings.TrimSpace(r.URL.Query().Get("lang"))
	if value == "" {
		value = r.Header.Get("Accept-Language")
	}
	tags, _, _ := language.ParseAcceptLanguage(strings.ReplaceAll(value, "_", "-"))
	for _, tag := range tags {
		base, _, _ := tag.Raw()
		if b := base.String(); b == "zh" || b == "en" {
			lang = b
			break
		}
	}
	w.Header().Set("Content-Language", lang)
	w.Header().Add("Vary", "Accept-Language")
	return lang
}

func (s *Server) docs(w http.ResponseWriter, r *http.Request) {
	lang := docLanguage(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := docsPage.Execute(w, lang); err != nil {
		s.log.Debug("write swagger page failed", "error", err)
	}
}

var zhSummaries = map[string]string{
	"/healthz": "服务状态与数据库加载时间", "/geoip": "综合查询 IP 地理位置和 ASN", "/country": "根据 IP 查询国家或地区", "/city": "根据 IP 查询城市", "/asn": "根据 IP 查询自治系统",
	"/ip": "获取 IP 地址", "/ip/info": "查询 IP 版本和地址类型", "/ip/network": "查询 IP 匹配的网络前缀", "/geoip/batch": "批量查询 1 至 100 个 IP，按输入顺序返回", "/region": "根据 IP 查询省州",
	"/country/query": "查询国家和地区列表", "/region/query": "查询一级行政区列表", "/city/query": "查询城市和城镇", "/location/search": "跨国家、地区和城市搜索地名", "/postal/query": "查询邮政编码", "/asn/query": "按编号或组织名称搜索 ASN",
	"/continent/query": "查询各大洲", "/phone/query": "查询国际电话区号", "/currency/query": "查询货币", "/language/query": "查询语言编码及显示名称",
	"/city/nearby": "按距离查询附近城市（公里）", "/location/reverse": "按经纬度查找最近城市，不判断行政边界", "/location/distance": "计算两点间的球面距离（公里）",
	"/timezone": "查询 IP 对应时区和当地时间", "/timezone/query": "查询 IANA 时区列表", "/timezone/convert": "转换不同时区的时间",
}

// Keep field names and enum values stable across localized specifications.
var docParams = map[string][2]string{
	"ip":           {"IPv4 or IPv6. Omit to use CF-Connecting-IP, X-Real-IP, X-Forwarded-For or the connection address, in order.", "IPv4 或 IPv6。留空时依次读取 CF-Connecting-IP、X-Real-IP、X-Forwarded-For 和连接地址。"},
	"lang":         {"Result language. Defaults to Accept-Language, then English.", "查询结果语言，如 zh 或 en。默认读取 Accept-Language，未指定时使用英文。"},
	"country_code": {"Two-letter country code, e.g. US", "两位国家或地区编码，例如 US"}, "region_code": {"Region code, e.g. CA", "省州编码，例如 CA"}, "city_code": {"Numeric GeoNames ID", "城市的 GeoNames 数字编号"},
	"page": {"Page number, starting at 1", "页码，从 1 开始"}, "page_size": {"Items per page (1–500)", "每页条数（1–500）"}, "keyword": {"Search keyword", "搜索关键词"}, "type": {"Place type", "地名类型"}, "level": {"city: major cities; town: include towns; all: all localities", "city：主要城市；town：包含乡镇；all：全部聚居地"},
	"latitude": {"Latitude (-90 to 90)", "纬度（-90 至 90）"}, "longitude": {"Longitude (-180 to 180)", "经度（-180 至 180）"}, "radius": {"Search radius in kilometers", "搜索半径，单位为公里"}, "format": {"Output format", "返回格式"}, "database": {"MMDB database", "要查询的 MMDB 数据库"}, "post_code": {"Postal code", "邮政编码"}, "asn": {"Autonomous system number", "自治系统编号"}, "time": {"Local time (YYYY-MM-DD HH:mm:ss)", "当地时间（YYYY-MM-DD HH:mm:ss）"}, "from": {"Source IANA time zone", "原始 IANA 时区"}, "to": {"Target IANA time zone", "目标 IANA 时区"},
}

func localizePaths(paths map[string]any, lang string) {
	idx := 0
	if lang == "zh" {
		idx = 1
	}
	for path, methods := range paths {
		for _, operation := range methods.(map[string]any) {
			op := operation.(map[string]any)
			if idx == 1 {
				op["summary"] = zhSummaries[path]
				op["tags"] = []string{"接口"}
				for status, v := range op["responses"].(map[string]any) {
					text := map[string]string{"200": "查询成功", "400": "请求参数无效", "404": "未找到数据或数据库不可用", "503": "服务暂不可用"}[status]
					if path == "/healthz" {
						text = "服务状态与数据库信息"
					}
					v.(map[string]any)["description"] = text
				}
				if body, ok := op["requestBody"].(map[string]any); ok {
					body["description"] = "ips 为 IP 地址数组，lang 为可选的结果语言。"
				}
			}
			params, _ := op["parameters"].([]any)
			for _, raw := range params {
				param := raw.(map[string]any)
				name := param["name"].(string)
				if strings.HasPrefix(name, "latitude") || strings.HasPrefix(name, "longitude") {
					name = strings.TrimRight(name, "12")
				}
				if label, ok := docParams[name]; ok {
					param["description"] = label[idx]
				}
				if schema, ok := param["schema"].(map[string]any); ok {
					delete(schema, "description")
				}
			}
		}
	}
}
