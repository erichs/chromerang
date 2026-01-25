package urlutil

import (
	"net/url"
	"strings"
)

var trackingParams = map[string]struct{}{
	"fbclid": {},
	"gclid":  {},
	"yclid":  {},
	"mc_cid": {},
	"mc_eid": {},
	"ref":    {},
}

// Canonicalize normalizes a URL for dedupe and indexing.
func Canonicalize(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	parsed.Host = strings.TrimSuffix(parsed.Host, ":80")
	parsed.Host = strings.TrimSuffix(parsed.Host, ":443")

	if parsed.Host == "docs.github.com" && strings.HasPrefix(parsed.Path, "/en/") {
		parsed.Path = strings.TrimPrefix(parsed.Path, "/en")
		if parsed.Path == "" {
			parsed.Path = "/"
		}
	}

	if parsed.RawQuery != "" {
		query := parsed.Query()
		for key := range query {
			if strings.HasPrefix(key, "utm_") {
				query.Del(key)
				continue
			}
			if _, ok := trackingParams[key]; ok {
				query.Del(key)
			}
		}
		parsed.RawQuery = query.Encode()
	}

	if parsed.Path == "" {
		parsed.Path = "/"
	}

	return parsed.String()
}
