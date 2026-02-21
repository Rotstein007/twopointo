package edge

import (
	"net/http"
	"strings"

	"github.com/twopointo/server/internal/shared"
)

// handleWS authenticates the request and upgrades to WebSocket.
// Token may be supplied as ?token=<access_token> (preferred for WS clients)
// or as Authorization: Bearer <access_token>.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if s.hub == nil {
		shared.WriteError(w, http.StatusServiceUnavailable, "unavailable", "realtime not configured")
		return
	}

	// Extract token from query param or Authorization header.
	tok := r.URL.Query().Get("token")
	if tok == "" {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			tok = strings.TrimPrefix(auth, "Bearer ")
		}
	}
	if tok == "" {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing token")
		return
	}

	userID, err := s.jwks.ValidateToken(tok)
	if err != nil {
		s.logger.Debug("WS auth failed", "error", err)
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
		return
	}

	s.hub.HandleConn(w, r, userID)
}
