package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"room/internal/identity/domain"
)

// Runs against the real database from DATABASE_URL and deletes only the rows it created.
func setup(t *testing.T) (*Repository, string) {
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
	name := fmt.Sprintf("it%d", time.Now().UnixNano()) // valid username, unique per run
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE lower(name) = $1`, name); err != nil {
			t.Error(err)
		}
	})
	return New(pool), name
}

func TestCreateAndFind(t *testing.T) {
	repo, name := setup(t)
	ctx := t.Context()

	u, err := domain.NewUser(name, "password1")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateUser(ctx, u); err != nil || u.ID == 0 {
		t.Fatalf("CreateUser: id = %d, err = %v", u.ID, err)
	}

	// Same name in a different case is a duplicate.
	dup, _ := domain.NewUser(strings.ToUpper(name), "password1")
	if err := repo.CreateUser(ctx, dup); !errors.Is(err, domain.ErrUsernameTaken) {
		t.Fatalf("duplicate: err = %v, want ErrUsernameTaken", err)
	}

	got, err := repo.UserByName(ctx, strings.ToUpper(name))
	if err != nil || got.ID != u.ID || got.Name != name || !got.CheckPassword("password1") {
		t.Fatalf("UserByName = %+v, %v", got, err)
	}

	if _, err := repo.UserByName(ctx, name+"x"); !errors.Is(err, domain.ErrBadCredentials) {
		t.Fatalf("unknown user: err = %v, want ErrBadCredentials", err)
	}
}

func TestSessions(t *testing.T) {
	repo, name := setup(t)
	ctx := t.Context()

	u, _ := domain.NewUser(name, "password1")
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	live, expired := []byte("live-"+name), []byte("expired-"+name)
	if err := repo.CreateSession(ctx, live, u.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateSession(ctx, expired, u.ID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	if got, err := repo.SessionUser(ctx, live); err != nil || got.ID != u.ID || got.Name != name {
		t.Fatalf("SessionUser(live) = %+v, %v", got, err)
	}
	if _, err := repo.SessionUser(ctx, expired); !errors.Is(err, domain.ErrNoSession) {
		t.Fatalf("expired: err = %v, want ErrNoSession", err)
	}
	if _, err := repo.SessionUser(ctx, []byte("nope")); !errors.Is(err, domain.ErrNoSession) {
		t.Fatalf("unknown: err = %v, want ErrNoSession", err)
	}

	if err := repo.DeleteSession(ctx, live); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteSession(ctx, live); err != nil { // idempotent
		t.Fatal(err)
	}
	if _, err := repo.SessionUser(ctx, live); !errors.Is(err, domain.ErrNoSession) {
		t.Fatalf("after delete: err = %v, want ErrNoSession", err)
	}
}
