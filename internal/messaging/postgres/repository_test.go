package postgres

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"room/internal/messaging/domain"
)

// fixture runs against the real database from DATABASE_URL and deletes only the
// rows it created, so it is safe to run next to your own data.
type fixture struct {
	*Repository
	t     *testing.T
	rooms []int64
	users []int64
}

func setup(t *testing.T) *fixture {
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

	f := &fixture{Repository: New(pool), t: t}
	t.Cleanup(func() {
		ctx := context.Background() // t.Context() is already cancelled here
		// Deleting rooms cascades to their members and messages; users go last.
		if _, err := pool.Exec(ctx, `DELETE FROM rooms WHERE id = ANY($1)`, f.rooms); err != nil {
			t.Error(err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, f.users); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *fixture) user() domain.UserID {
	f.t.Helper()
	var id int64
	err := f.pool.QueryRow(f.t.Context(), `INSERT INTO users (name, password_hash) VALUES ('itest-' || gen_random_uuid(), 'x') RETURNING id`).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	f.users = append(f.users, id)
	return domain.UserID(id)
}

func (f *fixture) room() *domain.Room {
	f.t.Helper()
	r, err := domain.NewRoom("itest")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.CreateRoom(f.t.Context(), r); err != nil {
		f.t.Fatal(err)
	}
	f.rooms = append(f.rooms, int64(r.ID))
	return r
}

func (f *fixture) texts(roomID domain.RoomID, before domain.MessageID, limit int) []string {
	f.t.Helper()
	msgs, err := f.Messages(f.t.Context(), roomID, before, limit)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		out = append(out, m.Text)
	}
	return out
}

func TestCreateAndLoadRoom(t *testing.T) {
	f := setup(t)
	ctx := t.Context()

	created := f.room()
	if created.ID == 0 {
		t.Fatal("CreateRoom didn't set the ID")
	}

	got, err := f.Room(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.InviteCode == "" || got.InviteCode != created.InviteCode {
		t.Fatalf("invite code: created %q, loaded %q", created.InviteCode, got.InviteCode)
	}
	if got.ID != created.ID || got.Name != "itest" || len(got.Members) != 0 {
		t.Fatalf("got %+v", got)
	}

	if _, err := f.Room(ctx, 1<<62); err != domain.ErrRoomNotFound {
		t.Fatalf("err = %v, want ErrRoomNotFound", err)
	}
}

func TestMembers(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	a, b := f.user(), f.user()
	room := f.room()

	for _, u := range []domain.UserID{a, a, b} { // adding a twice must be a no-op
		if err := f.AddMember(ctx, room.ID, u); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.Room(ctx, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []domain.UserID{a, b}; !slices.Equal(got.Members, want) {
		t.Fatalf("members = %v, want %v", got.Members, want)
	}

	for range 2 { // removing a twice must not fail
		if err := f.RemoveMember(ctx, room.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = f.Room(ctx, room.ID)
	if want := []domain.UserID{b}; !slices.Equal(got.Members, want) {
		t.Fatalf("members = %v, want %v", got.Members, want)
	}
}

func TestMessages(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	turuu := f.user()
	room, other := f.room(), f.room()
	room.Join(turuu)
	other.Join(turuu)

	var ids []domain.MessageID
	for _, text := range []string{"one", "two", "three"} {
		m, err := room.Post(turuu, text)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := f.AppendMessage(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		if saved.ID == 0 || saved.RoomID != room.ID || saved.From != turuu || saved.Text != text {
			t.Fatalf("saved = %+v", saved)
		}
		ids = append(ids, saved.ID)
	}
	if !slices.IsSorted(ids) || ids[0] == ids[1] || ids[1] == ids[2] {
		t.Fatalf("ids should be strictly increasing, got %v", ids)
	}

	// a message in another room must never show up
	m, _ := other.Post(turuu, "elsewhere")
	if _, err := f.AppendMessage(ctx, m); err != nil {
		t.Fatal(err)
	}

	if got, want := f.texts(room.ID, 0, 10), []string{"three", "two", "one"}; !slices.Equal(got, want) {
		t.Fatalf("all = %v, want %v", got, want)
	}
	if got, want := f.texts(room.ID, 0, 2), []string{"three", "two"}; !slices.Equal(got, want) {
		t.Fatalf("limit 2 = %v, want %v", got, want)
	}
	if got, want := f.texts(room.ID, ids[1], 10), []string{"one"}; !slices.Equal(got, want) {
		t.Fatalf("before %d = %v, want %v", ids[1], got, want)
	}
	if got := f.texts(room.ID, 0, 0); len(got) != 0 {
		t.Fatalf("limit 0 = %v, want none", got)
	}
}

func TestMissingRoomOrUserIsReported(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	u := f.user()
	room := f.room()
	const missing = 1 << 62

	if err := f.AddMember(ctx, missing, u); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("AddMember missing room: err = %v, want ErrRoomNotFound", err)
	}
	if err := f.AddMember(ctx, room.ID, missing); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("AddMember missing user: err = %v, want ErrUserNotFound", err)
	}
	if _, err := f.AppendMessage(ctx, domain.Message{RoomID: missing, From: u, Text: "x"}); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("AppendMessage missing room: err = %v, want ErrRoomNotFound", err)
	}
	if _, err := f.AppendMessage(ctx, domain.Message{RoomID: room.ID, From: missing, Text: "x"}); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("AppendMessage missing user: err = %v, want ErrUserNotFound", err)
	}
}

func TestRoomsAndUserName(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	u := f.user()
	room := f.room()

	has := func(rooms []domain.Room) bool {
		return slices.ContainsFunc(rooms, func(r domain.Room) bool { return r.ID == room.ID && r.Name == "itest" })
	}
	rooms, err := f.Rooms(ctx, u)
	if err != nil || has(rooms) {
		t.Fatalf("before joining: Rooms = %+v, err = %v, want room %d absent", rooms, err, room.ID)
	}
	if err := f.AddMember(ctx, room.ID, u); err != nil {
		t.Fatal(err)
	}
	rooms, err = f.Rooms(ctx, u)
	if err != nil || !has(rooms) {
		t.Fatalf("after joining: Rooms = %+v, err = %v, missing room %d", rooms, err, room.ID)
	}

	if name, err := f.UserName(ctx, u); err != nil || !strings.HasPrefix(name, "itest-") {
		t.Fatalf("UserName = %q, %v", name, err)
	}
	if _, err := f.UserName(ctx, 1<<62); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("UserName missing: err = %v, want ErrUserNotFound", err)
	}
}

func TestAdminsAndBans(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	a, b := f.user(), f.user()

	room, _ := domain.NewRoom("itest")
	room.Join(a)
	room.Join(b)
	room.Admins = []domain.UserID{a}
	if err := f.CreateRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	f.rooms = append(f.rooms, int64(room.ID))

	got, err := f.Room(ctx, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Members, []domain.UserID{a, b}) || !slices.Equal(got.Admins, []domain.UserID{a}) || len(got.Banned) != 0 {
		t.Fatalf("got members %v admins %v banned %v", got.Members, got.Admins, got.Banned)
	}

	for range 2 { // banning twice must not fail
		if err := f.Ban(ctx, room.ID, b); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = f.Room(ctx, room.ID)
	if !slices.Equal(got.Members, []domain.UserID{a}) || !slices.Equal(got.Banned, []domain.UserID{b}) {
		t.Fatalf("after ban: members %v banned %v", got.Members, got.Banned)
	}

	if err := f.Ban(ctx, room.ID, 1<<62); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("unknown user: err = %v, want ErrUserNotFound", err)
	}
}
