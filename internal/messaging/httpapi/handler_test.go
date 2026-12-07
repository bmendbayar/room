package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"room/internal/messaging/domain"
	"room/internal/messaging/postgres"
)

// env runs the real handler against the real database from DATABASE_URL and deletes
// only the rows it created.
type env struct {
	t     *testing.T
	h     http.Handler
	rooms []int64
	users []int64
	codes map[domain.RoomID]string // invite codes of the rooms e.room created
	pool  *pgxpool.Pool
}

func setup(t *testing.T) *env {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close) // registered first, so it runs after the row cleanup below
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("database not reachable (is docker compose up?): %v", err)
	}

	e := &env{t: t, h: New(postgres.New(pool), headerAuth), pool: pool, codes: map[domain.RoomID]string{}}
	t.Cleanup(func() {
		ctx := context.Background() // t.Context() is already cancelled here
		// Deleting rooms cascades to their members and messages; users go last.
		if _, err := pool.Exec(ctx, `DELETE FROM rooms WHERE id = ANY($1)`, e.rooms); err != nil {
			t.Error(err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, e.users); err != nil {
			t.Error(err)
		}
	})
	return e
}

func (e *env) user() domain.UserID {
	e.t.Helper()
	var id int64
	err := e.pool.QueryRow(e.t.Context(), `INSERT INTO users (name, password_hash) VALUES ('itest-' || gen_random_uuid(), 'x') RETURNING id`).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	e.users = append(e.users, id)
	return domain.UserID(id)
}

// headerAuth is a test stand-in for the identity context: it trusts X-User-ID.
func headerAuth(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.Header.Get("X-User-ID"), 10, 64)
	if err != nil || id <= 0 {
		return 0, nil
	}
	return id, nil
}

// do sends a request as the given user (0 sends no X-User-ID header).
func (e *env) do(user domain.UserID, method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequestWithContext(e.t.Context(), method, path, strings.NewReader(body))
	if user != 0 {
		req.Header.Set("X-User-ID", strconv.FormatInt(int64(user), 10))
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) expect(rec *httptest.ResponseRecorder, status int) {
	e.t.Helper()
	if rec.Code != status {
		e.t.Fatalf("status = %d, want %d; body: %s", rec.Code, status, rec.Body)
	}
}

func (e *env) room(user domain.UserID, name string) domain.RoomID {
	e.t.Helper()
	rec := e.do(user, "POST", "/rooms", fmt.Sprintf(`{"name":%q}`, name))
	e.expect(rec, http.StatusCreated)
	var got struct {
		roomJSON
		InviteCode string `json:"invite_code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.ID == 0 || got.Name != name || got.InviteCode == "" {
		e.t.Fatalf("room = %+v, err = %v", got, err)
	}
	e.rooms = append(e.rooms, int64(got.ID))
	e.codes[got.ID] = got.InviteCode
	return got.ID
}

// join sends PUT /rooms/{id}/members/me with the room's real invite code.
func (e *env) join(user domain.UserID, id domain.RoomID) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(user, "PUT", fmt.Sprintf("/rooms/%d/members/me", id), fmt.Sprintf(`{"code":%q}`, e.codes[id]))
}

func (e *env) texts(rec *httptest.ResponseRecorder) []string {
	e.t.Helper()
	e.expect(rec, http.StatusOK)
	var msgs []messageJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &msgs); err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		out = append(out, m.Text)
	}
	return out
}

func TestAuthRequired(t *testing.T) {
	h := New(nil, headerAuth) // every request here is rejected before the repository is touched
	for _, id := range []string{"", "abc", "0", "-3"} {
		req := httptest.NewRequestWithContext(t.Context(), "POST", "/rooms", strings.NewReader(`{"name":"x"}`))
		if id != "" {
			req.Header.Set("X-User-ID", id)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("X-User-ID %q: status = %d, want 401", id, rec.Code)
		}
	}
}

func TestMessagingFlow(t *testing.T) {
	e := setup(t)
	turuu, sanchir := e.user(), e.user()
	id := e.room(turuu, "itest")
	room := fmt.Sprintf("/rooms/%d", id)

	e.expect(e.join(turuu, id), http.StatusNoContent)
	e.expect(e.join(turuu, id), http.StatusNoContent) // joining twice is fine
	// a member can re-join without the code; an outsider can't join with none or a wrong one
	e.expect(e.do(turuu, "PUT", room+"/members/me", "{}"), http.StatusNoContent)
	e.expect(e.do(sanchir, "PUT", room+"/members/me", "{}"), http.StatusForbidden)
	e.expect(e.do(sanchir, "PUT", room+"/members/me", `{"code":"wrong"}`), http.StatusForbidden)
	e.expect(e.do(sanchir, "GET", room+"/messages", ""), http.StatusForbidden) // still not a member

	// an empty room lists as [] and not null
	rec := e.do(turuu, "GET", room+"/messages", "")
	e.expect(rec, http.StatusOK)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty room body = %q, want []", rec.Body)
	}

	var ids []domain.MessageID
	for _, text := range []string{"one", "two", "three"} {
		rec := e.do(turuu, "POST", room+"/messages", fmt.Sprintf(`{"text":%q}`, text))
		e.expect(rec, http.StatusCreated)
		var m messageJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m.ID == 0 || m.From != turuu || m.Text != text || m.At.IsZero() {
			t.Fatalf("saved message = %+v", m)
		}
		ids = append(ids, m.ID)
	}

	// sanchir never joined: he can neither post nor read
	e.expect(e.do(sanchir, "POST", room+"/messages", `{"text":"hey"}`), http.StatusForbidden)
	e.expect(e.do(sanchir, "GET", room+"/messages", ""), http.StatusForbidden)

	if got, want := e.texts(e.do(turuu, "GET", room+"/messages", "")), []string{"three", "two", "one"}; !slices.Equal(got, want) {
		t.Fatalf("all = %v, want %v", got, want)
	}
	if got, want := e.texts(e.do(turuu, "GET", room+"/messages?limit=1", "")), []string{"three"}; !slices.Equal(got, want) {
		t.Fatalf("limit=1 = %v, want %v", got, want)
	}
	older := fmt.Sprintf("%s/messages?before=%d", room, ids[2])
	if got, want := e.texts(e.do(turuu, "GET", older, "")), []string{"two", "one"}; !slices.Equal(got, want) {
		t.Fatalf("before newest = %v, want %v", got, want)
	}

	// the member list is members only
	e.expect(e.do(sanchir, "GET", room, ""), http.StatusForbidden)
	members := func() []domain.UserID {
		rec := e.do(turuu, "GET", room, "")
		e.expect(rec, http.StatusOK)
		var got struct {
			Members []domain.UserID `json:"members"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.Members
	}
	if got, want := members(), []domain.UserID{turuu}; !slices.Equal(got, want) {
		t.Fatalf("members = %v, want %v", got, want)
	}

	// once sanchir joins he can read the whole history
	e.expect(e.join(sanchir, id), http.StatusNoContent)
	if got, want := members(), []domain.UserID{turuu, sanchir}; !slices.Equal(got, want) {
		t.Fatalf("members = %v, want %v", got, want)
	}
	if got := e.texts(e.do(sanchir, "GET", room+"/messages", "")); len(got) != 3 {
		t.Fatalf("sanchir sees %v, want 3 messages", got)
	}

	// after leaving he is locked out again; leaving twice is fine
	e.expect(e.do(sanchir, "DELETE", room+"/members/me", ""), http.StatusNoContent)
	e.expect(e.do(sanchir, "DELETE", room+"/members/me", ""), http.StatusNoContent)
	e.expect(e.do(sanchir, "GET", room+"/messages", ""), http.StatusForbidden)
}

func TestBadRequests(t *testing.T) {
	e := setup(t)
	turuu := e.user()
	id := e.room(turuu, "itest")
	room := fmt.Sprintf("/rooms/%d", id)
	e.expect(e.join(turuu, id), http.StatusNoContent)
	code := fmt.Sprintf(`{"code":%q}`, e.codes[id])
	missing := "/rooms/" + strconv.FormatInt(1<<62, 10)
	ghost := domain.UserID(1 << 62) // a caller that isn't in the users table

	for _, c := range []struct {
		name         string
		user         domain.UserID
		method, path string
		body         string
		want         int
	}{
		{"room id is not a number", turuu, "GET", "/rooms/abc/messages", "", 400},
		{"get missing room", turuu, "GET", missing, "", 404},
		{"list in missing room", turuu, "GET", missing + "/messages", "", 404},
		{"join missing room", turuu, "PUT", missing + "/members/me", code, 404},
		{"join body is not JSON", turuu, "PUT", room + "/members/me", "{", 400},
		{"post in missing room", turuu, "POST", missing + "/messages", `{"text":"x"}`, 404},
		{"caller does not exist", ghost, "PUT", room + "/members/me", code, 401},
		{"room body is not JSON", turuu, "POST", "/rooms", "{", 400},
		{"room name is blank", turuu, "POST", "/rooms", `{"name":"  "}`, 400},
		{"message body is not JSON", turuu, "POST", room + "/messages", "{", 400},
		{"message text is blank", turuu, "POST", room + "/messages", `{"text":" "}`, 400},
		{"limit is zero", turuu, "GET", room + "/messages?limit=0", "", 400},
		{"limit is not a number", turuu, "GET", room + "/messages?limit=abc", "", 400},
		{"before is negative", turuu, "GET", room + "/messages?before=-1", "", 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.t = t
			e.expect(e.do(c.user, c.method, c.path, c.body), c.want)
		})
	}
}

func TestRoomsAndUsers(t *testing.T) {
	e := setup(t)
	turuu := e.user()
	id := e.room(turuu, "itest")

	list := func(u domain.UserID) []roomJSON {
		rec := e.do(u, "GET", "/rooms", "")
		e.expect(rec, http.StatusOK)
		var rooms []roomJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &rooms); err != nil {
			t.Fatal(err)
		}
		return rooms
	}
	// only joined rooms are listed; the creator is already in
	sanchir := e.user()
	if rooms := list(sanchir); slices.Contains(rooms, roomJSON{id, "itest"}) {
		t.Fatalf("rooms = %+v, lists %d before joining", rooms, id)
	}
	e.expect(e.join(sanchir, id), http.StatusNoContent)
	for _, u := range []domain.UserID{turuu, sanchir} {
		if rooms := list(u); !slices.Contains(rooms, roomJSON{id, "itest"}) {
			t.Fatalf("rooms = %+v, missing %d", rooms, id)
		}
	}

	rec := e.do(turuu, "GET", fmt.Sprintf("/users/%d", turuu), "")
	e.expect(rec, http.StatusOK)
	var u struct {
		ID   domain.UserID `json:"id"`
		Name string        `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.ID != turuu || !strings.HasPrefix(u.Name, "itest-") {
		t.Fatalf("user = %+v, err = %v", u, err)
	}

	e.expect(e.do(turuu, "GET", "/users/"+strconv.FormatInt(1<<62, 10), ""), http.StatusNotFound)
	e.expect(e.do(turuu, "GET", "/users/abc", ""), http.StatusBadRequest)
}

func TestAuthFailureIs500(t *testing.T) {
	h := New(nil, func(*http.Request) (int64, error) { return 0, errors.New("db down") })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/rooms", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestKickAndBan(t *testing.T) {
	e := setup(t)
	admin, bob, carol := e.user(), e.user(), e.user()
	id := e.room(admin, "itest")
	room := fmt.Sprintf("/rooms/%d", id)
	e.expect(e.do(admin, "GET", room+"/messages", ""), http.StatusOK) // creator is already a member
	e.expect(e.join(bob, id), http.StatusNoContent)
	e.expect(e.join(carol, id), http.StatusNoContent)

	kick := func(by, target domain.UserID) *httptest.ResponseRecorder {
		return e.do(by, "DELETE", fmt.Sprintf("%s/members/%d", room, target), "")
	}
	ban := func(by, target domain.UserID) *httptest.ResponseRecorder {
		return e.do(by, "PUT", fmt.Sprintf("%s/bans/%d", room, target), "")
	}

	e.expect(kick(bob, carol), http.StatusForbidden) // not an admin
	e.expect(ban(bob, carol), http.StatusForbidden)
	e.expect(kick(admin, admin), http.StatusForbidden) // can't remove an admin, even yourself

	e.expect(kick(admin, bob), http.StatusNoContent)
	e.expect(kick(admin, bob), http.StatusNoContent) // idempotent
	e.expect(e.do(bob, "GET", room+"/messages", ""), http.StatusForbidden)
	e.expect(e.join(bob, id), http.StatusNoContent) // a kick isn't a ban

	e.expect(ban(admin, bob), http.StatusNoContent)
	e.expect(ban(admin, bob), http.StatusNoContent)
	e.expect(e.do(bob, "GET", room+"/messages", ""), http.StatusForbidden)
	e.expect(e.join(bob, id), http.StatusForbidden)  // banned, even with the right code
	e.expect(kick(bob, carol), http.StatusForbidden) // a banned user is no longer a member

	e.expect(ban(admin, 1<<62), http.StatusNotFound)
	e.expect(e.do(admin, "PUT", room+"/bans/abc", ""), http.StatusBadRequest)

	rec := e.do(admin, "GET", room, "")
	e.expect(rec, http.StatusOK)
	var info struct{ Admins []domain.UserID }
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || !slices.Equal(info.Admins, []domain.UserID{admin}) {
		t.Fatalf("admins = %v, err = %v", info.Admins, err)
	}
}
