package api

import (
	"net/http"
	"strings"
)

// corsPolicy decides which browser origins may read the public, read-only endpoints.
// It never sets Access-Control-Allow-Credentials, so session cookies are never usable cross-origin.
type corsPolicy struct {
	any     bool
	origins map[string]bool
}

// parseCORSOrigins reads CORS_ALLOWED_ORIGINS: empty disables CORS, "*" allows any origin,
// otherwise a comma-separated list of exact origins such as "https://example.com".
func parseCORSOrigins(raw string) corsPolicy {
	p := corsPolicy{origins: map[string]bool{}}
	for _, o := range strings.Split(raw, ",") {
		o = strings.ToLower(strings.TrimRight(strings.TrimSpace(o), "/"))
		switch o {
		case "":
		case "*":
			p.any = true
		default:
			p.origins[o] = true
		}
	}
	return p
}

func (p corsPolicy) wrap(next http.HandlerFunc) http.HandlerFunc {
	if !p.any && len(p.origins) == 0 {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			h := w.Header()
			if p.any {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				// The answer depends on the request's Origin, so shared caches must key on it.
				h.Add("Vary", "Origin")
				if p.origins[strings.ToLower(origin)] {
					h.Set("Access-Control-Allow-Origin", origin)
				}
			}
		}
		next(w, r)
	}
}
