package domain

import (
	"context"
	"errors"
	"regexp"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidUsername = errors.New("username must be 3-32 characters: letters, digits, _ or -")
	ErrInvalidPassword = errors.New("password must be 8-72 characters")
	ErrUsernameTaken   = errors.New("username already taken")
	ErrBadCredentials  = errors.New("invalid username or password")
	ErrNoSession       = errors.New("not signed in")
)

type UserID int64

type User struct {
	ID           UserID
	Name         string
	PasswordHash string
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

// NewUser validates and hashes; the repository assigns ID.
func NewUser(name, password string) (*User, error) {
	if !usernameRe.MatchString(name) {
		return nil, ErrInvalidUsername
	}
	// 72 is bcrypt's input limit; reject longer instead of silently truncating.
	if len(password) < 8 || len(password) > 72 {
		return nil, ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &User{Name: name, PasswordHash: string(hash)}, nil
}

func (u *User) CheckPassword(password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
}

type Repository interface {
	// CreateUser fills u.ID; returns ErrUsernameTaken on a case-insensitive duplicate.
	CreateUser(ctx context.Context, u *User) error
	// UserByName is case-insensitive; returns ErrBadCredentials when there is no such user.
	UserByName(ctx context.Context, name string) (*User, error)
	// CreateSession stores the SHA-256 of a session token, never the token itself.
	CreateSession(ctx context.Context, tokenHash []byte, u UserID, expires time.Time) error
	// SessionUser returns the user for a live session; ErrNoSession if missing or expired.
	SessionUser(ctx context.Context, tokenHash []byte) (*User, error)
	// DeleteSession is idempotent.
	DeleteSession(ctx context.Context, tokenHash []byte) error
}
