package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"room/internal/identity/postgres"
)

// Runs the real handler against the real database from DATABASE_URL and deletes only the user it creates.
func setup(t *testing.T) (*API, string) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("database not reachable (is docker compose up?): %v", err)
	}
	name := fmt.Sprintf("it%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE lower(name) = $1`, name); err != nil {
			t.Error(err)
		}
	})
	return New(postgres.New(pool)), name
}

func post(t *testing.T, h http.Handler, path, user, pass string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(credentials{user, pass})
	req := httptest.NewRequestWithContext(t.Context(), "POST", path, strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d, body %s", rec.Code, status, rec.Body)
	}
}

func TestRegisterAndLogin(t *testing.T) {
	h, name := setup(t)

	rec := post(t, h, "/auth/register", name, "password1")
	expect(t, rec, http.StatusCreated)
	var u userJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.ID == 0 || u.Name != name {
		t.Fatalf("register body = %s, err = %v", rec.Body, err)
	}

	expect(t, post(t, h, "/auth/register", strings.ToUpper(name), "password1"), http.StatusConflict)
	expect(t, post(t, h, "/auth/register", "x", "password1"), http.StatusBadRequest)
	expect(t, post(t, h, "/auth/register", name+"2", "short"), http.StatusBadRequest)

	rec = post(t, h, "/auth/login", strings.ToUpper(name), "password1")
	expect(t, rec, http.StatusOK)
	var got userJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got != u {
		t.Fatalf("login body = %s, want %+v", rec.Body, u)
	}

	// A wrong password and an unknown user look the same.
	wrong := post(t, h, "/auth/login", name, "password2")
	unknown := post(t, h, "/auth/login", name+"nope", "password1")
	expect(t, wrong, http.StatusUnauthorized)
	expect(t, unknown, http.StatusUnauthorized)
	if wrong.Body.String() != unknown.Body.String() {
		t.Fatalf("bodies differ: %s vs %s", wrong.Body, unknown.Body)
	}
}

func TestBadJSON(t *testing.T) {
	h, _ := setup(t)
	for _, path := range []string{"/auth/register", "/auth/login"} {
		req := httptest.NewRequestWithContext(t.Context(), "POST", path, strings.NewReader("{"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		expect(t, rec, http.StatusBadRequest)
	}
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in response", cookieName)
	return nil
}

func withCookie(t *testing.T, h http.Handler, method, path string, c *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSessionLifecycle(t *testing.T) {
	h, name := setup(t)

	rec := post(t, h, "/auth/register", name, "password1")
	expect(t, rec, http.StatusCreated)
	reg := sessionCookie(t, rec)
	if !reg.HttpOnly || reg.SameSite != http.SameSiteStrictMode || reg.Path != "/" || reg.MaxAge <= 0 || reg.Value == "" {
		t.Fatalf("register cookie = %+v", reg)
	}

	// me works with the cookie and not without it or with an invented token.
	me := withCookie(t, h, "GET", "/auth/me", reg)
	expect(t, me, http.StatusOK)
	if !strings.Contains(me.Body.String(), name) {
		t.Fatalf("me body = %s", me.Body)
	}
	expect(t, withCookie(t, h, "GET", "/auth/me", nil), http.StatusUnauthorized)
	expect(t, withCookie(t, h, "GET", "/auth/me", &http.Cookie{Name: cookieName, Value: "made-up"}), http.StatusUnauthorized)

	// UserID is what messaging uses.
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
	if id, err := h.UserID(req); id != 0 || err != nil {
		t.Fatalf("UserID without cookie = %d, %v", id, err)
	}
	req.AddCookie(reg)
	if id, err := h.UserID(req); id <= 0 || err != nil {
		t.Fatalf("UserID with cookie = %d, %v", id, err)
	}

	// Each login gets its own token; logging in doesn't end the other session.
	login := post(t, h, "/auth/login", name, "password1")
	expect(t, login, http.StatusOK)
	second := sessionCookie(t, login)
	if second.Value == reg.Value {
		t.Fatal("login reused the registration token")
	}
	expect(t, withCookie(t, h, "GET", "/auth/me", reg), http.StatusOK)

	// A failed login sets no cookie.
	bad := post(t, h, "/auth/login", name, "wrong-password")
	expect(t, bad, http.StatusUnauthorized)
	if len(bad.Result().Cookies()) != 0 {
		t.Fatal("failed login set a cookie")
	}

	// Logout ends only that session, clears the cookie, and is idempotent.
	out := withCookie(t, h, "POST", "/auth/logout", reg)
	expect(t, out, http.StatusNoContent)
	if c := sessionCookie(t, out); c.MaxAge >= 0 {
		t.Fatalf("logout cookie not expired: %+v", c)
	}
	expect(t, withCookie(t, h, "GET", "/auth/me", reg), http.StatusUnauthorized)
	expect(t, withCookie(t, h, "GET", "/auth/me", second), http.StatusOK)
	expect(t, withCookie(t, h, "POST", "/auth/logout", reg), http.StatusNoContent)
	expect(t, withCookie(t, h, "POST", "/auth/logout", nil), http.StatusNoContent)
}
