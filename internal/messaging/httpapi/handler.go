package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"room/internal/messaging/domain"
)

type API struct{ repo domain.Repository }

// Authenticator identifies the caller of a request: (id > 0, nil) is a signed-in user,
// (0, nil) is not signed in, and an error is a failure to find out. The identity context provides it.
type Authenticator func(*http.Request) (int64, error)

// New returns the HTTP handler for the messaging API.
func New(repo domain.Repository, auth Authenticator) http.Handler {
	a := &API{repo}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /rooms", a.listRooms)
	mux.HandleFunc("GET /users/{id}", a.getUser)
	mux.HandleFunc("POST /rooms", a.createRoom)
	mux.HandleFunc("GET /rooms/{id}", a.getRoom)
	mux.HandleFunc("PUT /rooms/{id}/members/me", a.join)
	mux.HandleFunc("DELETE /rooms/{id}/members/me", a.leave)
	mux.HandleFunc("DELETE /rooms/{id}/members/{user}", a.kick)
	mux.HandleFunc("PUT /rooms/{id}/bans/{user}", a.ban)
	mux.HandleFunc("POST /rooms/{id}/messages", a.postMessage)
	mux.HandleFunc("GET /rooms/{id}/messages", a.listMessages)
	return requireUser(auth, mux)
}

type roomJSON struct {
	ID   domain.RoomID `json:"id"`
	Name string        `json:"name"`
}

// Fields must match domain.Message one for one: the handlers convert with messageJSON(m),
// so the compiler flags any drift.
type messageJSON struct {
	ID     domain.MessageID `json:"id"`
	RoomID domain.RoomID    `json:"room_id"`
	From   domain.UserID    `json:"from"`
	Text   string           `json:"text"`
	At     time.Time        `json:"at"`
}

func (a *API) createRoom(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	room, err := domain.NewRoom(req.Name)
	if err != nil {
		fail(w, err)
		return
	}
	room.Join(userOf(r)) // the creator is the first member and admin
	room.Admins = []domain.UserID{userOf(r)}
	if err := a.repo.CreateRoom(r.Context(), room); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		roomJSON
		InviteCode string `json:"invite_code"`
	}{roomJSON{room.ID, room.Name}, room.InviteCode})
}

func (a *API) listRooms(w http.ResponseWriter, r *http.Request) {
	rooms, err := a.repo.Rooms(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]roomJSON, len(rooms)) // non-nil, so no rooms is [] and not null
	for i, room := range rooms {
		out[i] = roomJSON{room.ID, room.Name}
	}
	writeJSON(w, http.StatusOK, out)
}

// getRoom is members only, like the message list, so outsiders can't see who is in a room.
func (a *API) getRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	room, err := a.repo.Room(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !room.IsMember(userOf(r)) {
		fail(w, domain.ErrNotMember)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ID      domain.RoomID   `json:"id"`
		Name    string          `json:"name"`
		Members []domain.UserID `json:"members"`
		Admins  []domain.UserID `json:"admins"`
		Invite  string          `json:"invite_code"`
	}{room.ID, room.Name, room.Members, room.Admins, room.InviteCode})
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	name, err := a.repo.UserName(r.Context(), domain.UserID(id))
	if errors.Is(err, domain.ErrUserNotFound) { // fail would say 401, but this ID isn't the caller's
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name})
}

func (a *API) join(w http.ResponseWriter, r *http.Request) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	room, err := a.repo.Room(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if err := room.CanJoin(userOf(r), req.Code); err != nil {
		fail(w, err)
		return
	}
	if err := a.repo.AddMember(r.Context(), id, userOf(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// leave is idempotent: leaving a room you aren't in, or one that doesn't exist, is also 204.
func (a *API) leave(w http.ResponseWriter, r *http.Request) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	if err := a.repo.RemoveMember(r.Context(), id, userOf(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removal is the shared part of kick and ban: only a member admin may remove a non-admin.
// An unknown target is a 404 here (fail would say 401, which is for the caller's own ID).
func (a *API) removal(w http.ResponseWriter, r *http.Request, act func(domain.RoomID, domain.UserID) error) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	target, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil || target <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	room, err := a.repo.Room(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !room.IsMember(userOf(r)) {
		fail(w, domain.ErrNotMember)
		return
	}
	if err := room.CanRemove(userOf(r), domain.UserID(target)); err != nil {
		fail(w, err)
		return
	}
	err = act(id, domain.UserID(target))
	if errors.Is(err, domain.ErrUserNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// kick removes a member, who may rejoin with the invite code. Kicking a non-member is a no-op 204.
func (a *API) kick(w http.ResponseWriter, r *http.Request) {
	a.removal(w, r, func(id domain.RoomID, u domain.UserID) error {
		return a.repo.RemoveMember(r.Context(), id, u)
	})
}

// ban removes the user and blocks them from rejoining, even with the code. Idempotent.
func (a *API) ban(w http.ResponseWriter, r *http.Request) {
	a.removal(w, r, func(id domain.RoomID, u domain.UserID) error {
		return a.repo.Ban(r.Context(), id, u)
	})
}

func (a *API) postMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &req) {
		return
	}
	room, err := a.repo.Room(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	m, err := room.Post(userOf(r), req.Text)
	if err != nil {
		fail(w, err)
		return
	}
	saved, err := a.repo.AppendMessage(r.Context(), m)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, messageJSON(saved))
}

func (a *API) listMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := roomID(w, r)
	if !ok {
		return
	}
	before, err1 := queryInt(r, "before", 0)
	limit, err2 := queryInt(r, "limit", 50)
	if err1 != nil || err2 != nil || before < 0 || limit < 1 {
		writeError(w, http.StatusBadRequest, "invalid before or limit")
		return
	}
	limit = min(limit, 100)

	room, err := a.repo.Room(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !room.IsMember(userOf(r)) {
		fail(w, domain.ErrNotMember)
		return
	}
	msgs, err := a.repo.Messages(r.Context(), id, domain.MessageID(before), int(limit))
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]messageJSON, len(msgs)) // non-nil, so an empty page is [] and not null
	for i, m := range msgs {
		out[i] = messageJSON(m)
	}
	writeJSON(w, http.StatusOK, out)
}

type userKey struct{}

func requireUser(auth Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := auth(r)
		if err != nil {
			fail(w, err)
			return
		}
		if id <= 0 {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		ctx := context.WithValue(r.Context(), userKey{}, domain.UserID(id))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userOf(r *http.Request) domain.UserID {
	return r.Context().Value(userKey{}).(domain.UserID)
}

func roomID(w http.ResponseWriter, r *http.Request) (domain.RoomID, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid room id")
		return 0, false
	}
	return domain.RoomID(id), true
}

func queryInt(r *http.Request, key string, def int64) (int64, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return def, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// Only the caller's own ID can be a missing user, so that is a 401, not a 404.
var statuses = []struct {
	err    error
	status int
}{
	{domain.ErrEmptyName, http.StatusBadRequest},
	{domain.ErrEmptyMessage, http.StatusBadRequest},
	{domain.ErrNotMember, http.StatusForbidden},
	{domain.ErrBadInvite, http.StatusForbidden},
	{domain.ErrNotAdmin, http.StatusForbidden},
	{domain.ErrTargetAdmin, http.StatusForbidden},
	{domain.ErrBanned, http.StatusForbidden},
	{domain.ErrRoomNotFound, http.StatusNotFound},
	{domain.ErrUserNotFound, http.StatusUnauthorized},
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
