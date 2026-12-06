package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	"room/internal/identity/domain"
)

const (
	cookieName  = "session"
	sessionLife = 30 * 24 * time.Hour // fixed, not sliding
)

type API struct {
	repo domain.Repository
	mux  *http.ServeMux
}

// New returns the identity API. It is an http.Handler; UserID is what other contexts use to identify callers.
func New(repo domain.Repository) *API {
	a := &API{repo: repo, mux: http.NewServeMux()}
	a.mux.HandleFunc("POST /auth/register", a.register)
	a.mux.HandleFunc("POST /auth/login", a.login)
	a.mux.HandleFunc("POST /auth/logout", a.logout)
	a.mux.HandleFunc("GET /auth/me", a.me)
	return a
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// startSession always issues a fresh token, so a token set before login is never reused.
func (a *API) startSession(w http.ResponseWriter, r *http.Request, id domain.UserID) error {
	token := rand.Text()
	expires := time.Now().Add(sessionLife)
	if err := a.repo.CreateSession(r.Context(), hashToken(token), id, expires); err != nil {
		return err
	}
	setCookie(w, r, token, int(sessionLife.Seconds()))
	return nil
}

func setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil, // shortcut: no HTTPS yet, so cookies travel in clear text; keep to loopback
	})
}

// sessionUser returns the signed-in user, or ErrNoSession when there is no valid cookie.
func (a *API) sessionUser(r *http.Request) (*domain.User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, domain.ErrNoSession
	}
	return a.repo.SessionUser(r.Context(), hashToken(c.Value))
}

// UserID identifies the caller from the session cookie: (0, nil) means not signed in, an error means a failure.
func (a *API) UserID(r *http.Request) (int64, error) {
	u, err := a.sessionUser(r)
	if errors.Is(err, domain.ErrNoSession) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int64(u.ID), nil
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	u, err := a.sessionUser(r)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userJSON{u.ID, u.Name})
}

// logout is idempotent: no cookie, or an unknown one, is also 204.
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := a.repo.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			fail(w, err)
			return
		}
	}
	setCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userJSON struct {
	ID   domain.UserID `json:"id"`
	Name string        `json:"name"`
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !decode(w, r, &req) {
		return
	}
	u, err := domain.NewUser(req.Username, req.Password)
	if err == nil {
		err = a.repo.CreateUser(r.Context(), u)
	}
	if err == nil {
		err = a.startSession(w, r, u.ID)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, userJSON{u.ID, u.Name})
}

// dummyHash gives unknown usernames the same bcrypt cost as known ones, so timing doesn't reveal which exist.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !decode(w, r, &req) {
		return
	}
	u, err := a.repo.UserByName(r.Context(), req.Username)
	if errors.Is(err, domain.ErrBadCredentials) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password))
		fail(w, err)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if !u.CheckPassword(req.Password) {
		fail(w, domain.ErrBadCredentials)
		return
	}
	if err := a.startSession(w, r, u.ID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userJSON{u.ID, u.Name})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

var statuses = []struct {
	err    error
	status int
}{
	{domain.ErrInvalidUsername, http.StatusBadRequest},
	{domain.ErrInvalidPassword, http.StatusBadRequest},
	{domain.ErrUsernameTaken, http.StatusConflict},
	{domain.ErrBadCredentials, http.StatusUnauthorized},
	{domain.ErrNoSession, http.StatusUnauthorized},
}

// fail writes a known domain error with its status; anything else is logged and hidden behind a 500.
func fail(w http.ResponseWriter, err error) {
	for _, s := range statuses {
		if errors.Is(err, s.err) {
			writeError(w, s.status, s.err.Error())
			return
		}
	}
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}
