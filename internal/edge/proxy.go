package edge

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/oklog/ulid/v2"
)

// makeReverseProxy creates a single-host reverse proxy to target.
// If passAuth is true, the Authorization header is forwarded unchanged
// (needed for identity endpoints such as token refresh).
// If false, Authorization is removed — the official API trusts X-User-ID
// injected by authMiddleware instead.
func makeReverseProxy(target *url.URL, passAuth bool) *httputil.ReverseProxy {
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.FlushInterval = -1 // enable streaming / SSE
	base := rp.Director
	rp.Director = func(req *http.Request) {
		base(req)
		req.Host = target.Host
		// X-Forwarded-For is appended automatically by ReverseProxy.
		req.Header.Set("X-Request-Id", ulid.Make().String())
		if !passAuth {
			req.Header.Del("Authorization")
		}
	}
	return rp
}

// corsMiddleware adds CORS response headers for requests whose Origin is in
// the allowed list. Preflight OPTIONS requests are answered with 204 and
// short-circuit further processing. Requests from unlisted origins receive no
// CORS headers (browser will reject the cross-origin response).
func corsMiddleware(allowedOrigins []string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o = strings.TrimSpace(o); o != "" {
			allowed[o] = struct{}{}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; ok {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "authorization,content-type")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
