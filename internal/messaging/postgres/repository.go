package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"room/internal/messaging/domain"
)

type Repository struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Repository { return &Repository{pool} }

var _ domain.Repository = (*Repository)(nil)

func fkError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		switch {
		case strings.Contains(pgErr.ConstraintName, "room_id"):
			return domain.ErrRoomNotFound
		case strings.Contains(pgErr.ConstraintName, "user_id"):
			return domain.ErrUserNotFound
		}
	}
	return err
}

func (r *Repository) CreateRoom(ctx context.Context, room *domain.Room) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("create room: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	err = tx.
		QueryRow(ctx, `INSERT INTO rooms (name) VALUES ($1) RETURNING id, invite_code`, room.Name).
		Scan(&room.ID, &room.InviteCode)
	if err != nil {
		return fmt.Errorf("create room: %w", err)
	}
	for _, u := range room.Members {
		_, err := tx.Exec(ctx, `INSERT INTO room_members (room_id, user_id, admin) VALUES ($1, $2, $3)`,
			room.ID, u, room.IsAdmin(u))
		if err != nil {
			return fmt.Errorf("create room: %w", fkError(err))
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("create room: %w", err)
	}
	return nil
}

func (r *Repository) Room(ctx context.Context, id domain.RoomID) (*domain.Room, error) {
	room := &domain.Room{ID: id}
	err := r.pool.
		QueryRow(ctx, `SELECT name, invite_code FROM rooms WHERE id = $1`, id).
		Scan(&room.Name, &room.InviteCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrRoomNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load room: %w", err)
	}

	rows, err := r.pool.
		Query(ctx, `SELECT user_id, admin FROM room_members WHERE room_id = $1 ORDER BY user_id`, id)
	if err != nil {
		return nil, fmt.Errorf("load members: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var u domain.UserID
		var admin bool
		if err := rows.Scan(&u, &admin); err != nil {
			return nil, fmt.Errorf("load members: %w", err)
		}
		room.Members = append(room.Members, u)
		if admin {
			room.Admins = append(room.Admins, u)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load members: %w", err)
	}

	rows, err = r.pool.Query(ctx, `SELECT user_id FROM room_bans WHERE room_id = $1 ORDER BY user_id`, id)
	if err != nil {
		return nil, fmt.Errorf("load bans: %w", err)
	}
	room.Banned, err = pgx.CollectRows(rows, pgx.RowTo[domain.UserID])
	if err != nil {
		return nil, fmt.Errorf("load bans: %w", err)
	}
	return room, nil
}

func (r *Repository) Rooms(ctx context.Context, u domain.UserID) ([]domain.Room, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT r.id, r.name FROM rooms r
		JOIN room_members m ON m.room_id = r.id
		WHERE m.user_id = $1 ORDER BY r.id`, u)
	if err != nil {
		return nil, fmt.Errorf("list rooms: %w", err)
	}
	rooms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Room, error) {
		var room domain.Room
		err := row.Scan(&room.ID, &room.Name)
		return room, err
	})
	if err != nil {
		return nil, fmt.Errorf("list rooms: %w", err)
	}
	return rooms, nil
}

func (r *Repository) UserName(ctx context.Context, u domain.UserID) (string, error) {
	var name string
	err := r.pool.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, u).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrUserNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load user: %w", err)
	}
	return name, nil
}

func (r *Repository) AddMember(
	ctx context.Context, roomID domain.RoomID, u domain.UserID,
) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO room_members (room_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, roomID, u)
	if err != nil {
		return fmt.Errorf("add member: %w", fkError(err))
	}
	return nil
}

func (r *Repository) Ban(ctx context.Context, roomID domain.RoomID, u domain.UserID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("ban: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	if _, err := tx.Exec(ctx,
		`INSERT INTO room_bans (room_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, roomID, u); err != nil {
		return fmt.Errorf("ban: %w", fkError(err))
	}
	if _, err := tx.Exec(ctx, `DELETE FROM room_members WHERE room_id = $1 AND user_id = $2`, roomID, u); err != nil {
		return fmt.Errorf("ban: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("ban: %w", err)
	}
	return nil
}

func (r *Repository) RemoveMember(
	ctx context.Context, roomID domain.RoomID, u domain.UserID,
) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM room_members WHERE room_id = $1 AND user_id = $2`, roomID, u)
	if err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	return nil
}

func (r *Repository) AppendMessage(
	ctx context.Context, m domain.Message,
) (domain.Message, error) {
	err := r.pool.QueryRow(ctx,
		`INSERT INTO messages (room_id, user_id, text, at) VALUES ($1, $2, $3, $4) RETURNING id`,
		m.RoomID, m.From, m.Text, m.At).Scan(&m.ID)
	if err != nil {
		return domain.Message{}, fmt.Errorf("append message: %w", fkError(err))
	}
	return m, nil
}

func (r *Repository) Messages(
	ctx context.Context, roomID domain.RoomID, before domain.MessageID, limit int,
) ([]domain.Message, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, room_id, user_id, text, at FROM messages
		 WHERE room_id = $1 AND ($2::bigint = 0 OR id < $2)
		 ORDER BY id DESC LIMIT $3`, roomID, before, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	msgs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Message])
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	return msgs, nil
}
