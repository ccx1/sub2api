package service

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

func openAICPSCookieNameAllowed(name string) bool {
	switch name {
	case "__Secure-next-auth.session-token", "__Secure-authjs.session-token", "oai-did", "cf_clearance", "__cf_bm", "_cfuvid":
		return true
	default:
		return false
	}
}

func openAICPSCookieDomain(domain string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(domain), "."), "."))
}

func openAICPSCookieDomainAllowed(domain string) bool {
	if domain == "" || len(domain) > 253 {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return false
			}
		}
	}
	return openAICPSCookieDomainMatches(domain, "chatgpt.com") || openAICPSCookieDomainMatches(domain, "openai.com")
}

func openAICPSCookieDomainMatches(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func openAICPSCookieOriginAllowed(origin *url.URL) bool {
	return origin != nil && (origin.Scheme == "https" || origin.Scheme == "wss") && origin.User == nil && openAICPSCookieDomainAllowed(openAICPSCookieDomain(origin.Hostname()))
}

func openAICPSCookiePathMatches(requestPath, path string) bool {
	if requestPath == "" {
		requestPath = "/"
	}
	return requestPath == path || strings.HasPrefix(requestPath, path) && (strings.HasSuffix(path, "/") || strings.HasPrefix(strings.TrimPrefix(requestPath, path), "/"))
}

func openAICPSCookieDefaultPath(path string) string {
	if index := strings.LastIndex(path, "/"); strings.HasPrefix(path, "/") && index > 0 {
		return path[:index]
	}
	return "/"
}

func openAICPSCookieMayReplay(cookie openAICPSCookie, target *url.URL) bool {
	if !openAICPSCookieOriginAllowed(target) || !openAICPSCookiePathMatches(target.Path, cookie.Path) {
		return false
	}
	host := openAICPSCookieDomain(target.Hostname())
	return host == cookie.Domain || !cookie.HostOnly && openAICPSCookieDomainMatches(host, cookie.Domain)
}

func openAICPSCookieValueValid(value string) bool {
	if value == "" || len(value) > openAICPSCookieHeaderLimit {
		return false
	}
	for _, char := range []byte(value) {
		if char < 0x21 || char > 0x7e || char == '"' || char == ';' || char == ',' || char == '\\' {
			return false
		}
	}
	return true
}

func openAICPSCookieValid(cookie openAICPSCookie, now time.Time) bool {
	return openAICPSCookieNameAllowed(cookie.Name) && openAICPSCookieValueValid(cookie.Value) && openAICPSCookieDomainAllowed(cookie.Domain) && openAICPSCookiePathValid(cookie.Path) && (!strings.HasPrefix(cookie.Name, "__Secure-") || cookie.Secure) && (cookie.ExpiresAt.IsZero() || cookie.ExpiresAt.After(now))
}

func openAICPSCookiePathValid(path string) bool {
	if !strings.HasPrefix(path, "/") || len(path) > 1024 {
		return false
	}
	for _, char := range []byte(path) {
		if char < 0x20 || char >= 0x7f || char == ';' {
			return false
		}
	}
	return true
}

func openAICPSCookieParse(origin *url.URL, header string, now time.Time) (openAICPSCookie, bool, bool) {
	parsed, err := http.ParseSetCookie(header)
	if err != nil || !openAICPSCookieNameAllowed(parsed.Name) || !openAICPSCookieOriginAllowed(origin) {
		return openAICPSCookie{}, false, false
	}
	host := openAICPSCookieDomain(origin.Hostname())
	domain := openAICPSCookieDomain(parsed.Domain)
	hostOnly := domain == ""
	if hostOnly {
		domain = host
	}
	if !openAICPSCookieDomainAllowed(domain) || !openAICPSCookieDomainMatches(host, domain) {
		return openAICPSCookie{}, false, false
	}
	path := parsed.Path
	if path == "" {
		path = openAICPSCookieDefaultPath(origin.Path)
	}
	expiry := parsed.Expires
	if parsed.MaxAge > 0 {
		// 避免把恶意 Max-Age 乘法溢出解释成已过期 Cookie。
		if int64(parsed.MaxAge) > int64((400*24*time.Hour)/time.Second) {
			expiry = now.Add(400 * 24 * time.Hour)
		} else {
			expiry = now.Add(time.Duration(parsed.MaxAge) * time.Second)
		}
	}
	remove := parsed.MaxAge < 0 || !expiry.IsZero() && !expiry.After(now)
	cookie := openAICPSCookie{Name: parsed.Name, Value: parsed.Value, Domain: domain, Path: path, HostOnly: hostOnly, Secure: parsed.Secure, ExpiresAt: expiry}
	if remove {
		return cookie, openAICPSCookiePathValid(path) && (!strings.HasPrefix(cookie.Name, "__Secure-") || cookie.Secure), true
	}
	return cookie, openAICPSCookieValid(cookie, now), false
}

func openAICPSCookieSeed(raw string) []openAICPSCookie {
	if raw == "" || len(raw) > openAICPSCookieHeaderLimit {
		return nil
	}
	request := &http.Request{Header: http.Header{"Cookie": {raw}}}
	result := make([]openAICPSCookie, 0, 6)
	for _, parsed := range request.Cookies() {
		cookie := openAICPSCookie{Name: parsed.Name, Value: parsed.Value, Domain: "chatgpt.com", Path: "/", HostOnly: true, Secure: true}
		if openAICPSCookieValid(cookie, time.Now()) && len(result) < openAICPSCookieCountLimit {
			result = append(result, cookie)
		}
	}
	return result
}

func openAICPSCookieKey(cookie openAICPSCookie) string {
	// RFC 6265 替换按 name/domain/path，host-only 不额外制造同名副本。
	return cookie.Name + "\x00" + cookie.Domain + "\x00" + cookie.Path
}
