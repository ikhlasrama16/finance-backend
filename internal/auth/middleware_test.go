package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireSessionProtectsAPIAndAllowsIngest(t *testing.T) {
	service := NewService(&memoryRepository{users: map[string]storedUser{}, sessions: map[string]Session{}})
	protected := RequireSession(service)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	response := httptest.NewRecorder()
	protected.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", response.Code)
	}
	ingest := httptest.NewRequest(http.MethodPost, "/api/v1/notifications", nil)
	response = httptest.NewRecorder()
	protected.ServeHTTP(response, ingest)
	if response.Code != http.StatusNoContent {
		t.Fatalf("ingest status=%d", response.Code)
	}

	apiKeyProtected := RequireSessionOrAPIKey(service, "secret-key")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	bearerReq := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	bearerReq.Header.Set("Authorization", "Bearer secret-key")
	response = httptest.NewRecorder()
	apiKeyProtected.ServeHTTP(response, bearerReq)
	if response.Code != http.StatusNoContent {
		t.Fatalf("bearer status=%d", response.Code)
	}

	headerKeyReq := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	headerKeyReq.Header.Set("X-API-Key", "secret-key")
	response = httptest.NewRecorder()
	apiKeyProtected.ServeHTTP(response, headerKeyReq)
	if response.Code != http.StatusNoContent {
		t.Fatalf("x-api-key status=%d", response.Code)
	}

	invalidKeyReq := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	invalidKeyReq.Header.Set("Authorization", "Bearer wrong-key")
	response = httptest.NewRecorder()
	apiKeyProtected.ServeHTTP(response, invalidKeyReq)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid bearer status=%d", response.Code)
	}
}

func TestRequireSessionAcceptsBearerSessionTokenAndLogoutRevokesIt(t *testing.T) {
	repo := &memoryRepository{users: map[string]storedUser{}, sessions: map[string]Session{}}
	service := NewService(repo)
	if _, err := service.EnsureBootstrapUser(t.Context(), "owner@example.com", "super-secret-pass"); err != nil {
		t.Fatalf("bootstrap user: %v", err)
	}
	session, err := service.Login(t.Context(), LoginInput{Email: "owner@example.com", Password: "super-secret-pass"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	handler := NewHandler(service, false)
	protectedMe := RequireSessionOrAPIKey(service, "ingest-key")(http.HandlerFunc(handler.Me))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+session.Token)
	res := httptest.NewRecorder()
	protectedMe.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer session token, got %d: %s", res.Code, res.Body.String())
	}

	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+session.Token)
	logoutRes := httptest.NewRecorder()
	handler.Logout(logoutRes, logoutReq)
	if logoutRes.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on logout, got %d", logoutRes.Code)
	}

	afterLogoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	afterLogoutReq.Header.Set("Authorization", "Bearer "+session.Token)
	afterLogoutRes := httptest.NewRecorder()
	protectedMe.ServeHTTP(afterLogoutRes, afterLogoutReq)
	if afterLogoutRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", afterLogoutRes.Code)
	}
}
