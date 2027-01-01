package auth

import (
	"net/http"
	"strings"
)

func RequireSession(service *Service) func(http.Handler) http.Handler {
	return RequireSessionOrAPIKey(service, "")
}

func RequireSessionOrAPIKey(service *Service, apiKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isPublic(r) {
				next.ServeHTTP(w, r)
				return
			}
			if apiKey != "" && checkAPIKey(r, apiKey) {
				next.ServeHTTP(w, r)
				return
			}
			token := sessionTokenFromRequest(r)
			if token == "" {
				unauthorized(w)
				return
			}
			user, found, err := service.Authenticate(r.Context(), token)
			if err != nil || !found {
				unauthorized(w)
				return
			}
			next.ServeHTTP(w, r.WithContext(userContext(r.Context(), user)))
		})
	}
}

func bearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return ""
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

func sessionTokenFromRequest(r *http.Request) string {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return strings.TrimSpace(cookie.Value)
	}
	return bearerToken(r)
}

func checkAPIKey(r *http.Request, apiKey string) bool {
	if token := bearerToken(r); token != "" && token == apiKey {
		return true
	}
	if headerKey := r.Header.Get("X-API-Key"); headerKey != "" && headerKey == apiKey {
		return true
	}
	return false
}

func isPublic(r *http.Request) bool {
	if r.URL.Path == "/" || r.URL.Path == "/api/v1/health" || r.URL.Path == "/api/v1/ready" {
		return true
	}
	if r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/logout" {
		return true
	}
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/notifications"
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"success":false,"error":"unauthorized"}` + "\n"))
}
