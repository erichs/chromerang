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

// Tokens returns a space-separated set of tokens derived from a URL.
func Tokens(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return strings.Join(tokenize(raw), " ")
	}

	tokens := make([]string, 0, 16)
	if host := parsed.Hostname(); host != "" {
		tokens = append(tokens, tokenize(host)...)
	}
	if path := parsed.Path; path != "" {
		tokens = append(tokens, tokenize(path)...)
	}
	for key, values := range parsed.Query() {
		tokens = append(tokens, tokenize(key)...)
		for _, value := range values {
			tokens = append(tokens, tokenize(value)...)
		}
	}
	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, " ")
}

func tokenize(value string) []string {
	value = strings.ToLower(value)
	return strings.FieldsFunc(value, func(r rune) bool {
		if r >= 'a' && r <= 'z' {
			return false
		}
		if r >= '0' && r <= '9' {
			return false
		}
		return true
	})
}
