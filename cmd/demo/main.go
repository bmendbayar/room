package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"room/internal/messaging/domain"
	"room/internal/messaging/postgres"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "seed" && os.Args[1] != "show") {
		log.Fatal("usage: demo seed|show")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	repo := postgres.New(pool)

	if os.Args[1] == "seed" {
		err = seed(ctx, pool, repo)
	} else {
		err = show(ctx, pool, repo)
	}
	if err != nil {
		log.Fatal(err)
	}
}

const demoPassword = "demo-password"

// Seeding twice fails on the unique username index; delete the demo users first.
func newUser(ctx context.Context, pool *pgxpool.Pool, name string) (id domain.UserID, err error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(demoPassword), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	err = pool.QueryRow(ctx, `INSERT INTO users (name, password_hash) VALUES ($1, $2) RETURNING id`, name, hash).Scan(&id)
	return
}

func newRoom(ctx context.Context, repo domain.Repository, name string, members ...domain.UserID) (*domain.Room, error) {
	room, err := domain.NewRoom(name)
	if err != nil {
		return nil, err
	}
	if err := repo.CreateRoom(ctx, room); err != nil {
		return nil, err
	}
	for _, u := range members {
		room.Join(u)
		if err := repo.AddMember(ctx, room.ID, u); err != nil {
			return nil, err
		}
	}
	return room, nil
}

func say(ctx context.Context, repo domain.Repository, r *domain.Room, u domain.UserID, text string) error {
	m, err := r.Post(u, text)
	if err != nil {
		return err
	}
	_, err = repo.AppendMessage(ctx, m)
	return err
}

func seed(ctx context.Context, pool *pgxpool.Pool, repo domain.Repository) error {
	turuu, err := newUser(ctx, pool, "demo-turuu")
	if err != nil {
		return err
	}
	sanchir, err := newUser(ctx, pool, "demo-sanchir")
	if err != nil {
		return err
	}

	general, err := newRoom(ctx, repo, "demo-general", turuu, sanchir)
	if err != nil {
		return err
	}
	random, err := newRoom(ctx, repo, "demo-random", sanchir)
	if err != nil {
		return err
	}

	for _, s := range []struct {
		room *domain.Room
		from domain.UserID
		text string
	}{
		{general, turuu, "hi sanchir"},
		{general, sanchir, "hey turuu"},
		{general, turuu, "is this being saved?"},
		{general, sanchir, "we'll find out after a restart"},
		{random, sanchir, "anyone here?"},
	} {
		if err := say(ctx, repo, s.room, s.from, s.text); err != nil {
			return err
		}
	}

	// the domain rule should reject this: turuu never joined demo-random
	err = say(ctx, repo, random, turuu, "let me in")
	fmt.Println("turuu posting in demo-random is rejected:", errors.Is(err, domain.ErrNotMember))
	fmt.Printf("seeded users %d,%d (password %q) and rooms %d,%d\n", turuu, sanchir, demoPassword, general.ID, random.ID)
	return nil
}

func show(ctx context.Context, pool *pgxpool.Pool, repo domain.Repository) error {
	type user struct {
		ID   domain.UserID
		Name string
	}
	rows, err := pool.Query(ctx, `SELECT id, name FROM users WHERE name LIKE 'demo-%'`)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowToStructByPos[user])
	if err != nil {
		return err
	}
	names := map[domain.UserID]string{}
	for _, u := range users {
		names[u.ID] = u.Name
	}

	rows, err = pool.Query(ctx, `SELECT id FROM rooms WHERE name LIKE 'demo-%' ORDER BY id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.RoomID])
	if err != nil {
		return err
	}

	for _, id := range ids {
		room, err := repo.Room(ctx, id)
		if err != nil {
			return err
		}
		var members []string
		for _, m := range room.Members {
			members = append(members, names[m])
		}
		fmt.Printf("room %d %q members=%v\n", room.ID, room.Name, members)

		msgs, err := repo.Messages(ctx, id, 0, 100)
		if err != nil {
			return err
		}
		slices.Reverse(msgs) // Messages returns newest first
		for _, m := range msgs {
			fmt.Printf("  [%d] %s: %s\n", m.ID, names[m.From], m.Text)
		}

		if p1, _ := repo.Messages(ctx, id, 0, 2); len(p1) == 2 {
			p2, err := repo.Messages(ctx, id, p1[1].ID, 2)
			if err != nil {
				return err
			}
			fmt.Printf("  paging: page1=%d page2=%d (limit 2)\n", len(p1), len(p2))
		}
	}
	return nil
}
