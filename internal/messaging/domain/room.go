package domain

import (
	"crypto/subtle"
	"errors"
	"slices"
	"strings"
	"time"
)

// IDs are assigned by the database
type (
	UserID    int64
	RoomID    int64
	MessageID int64
)

type Message struct {
	ID     MessageID
	RoomID RoomID
	From   UserID
	Text   string
	At     time.Time
}

type Room struct {
	ID      RoomID
	Name    string
	Members []UserID
	// InviteCode is a secret set by the database; joining a room needs it.
	InviteCode string
}

var (
	ErrEmptyName    = errors.New("room name can't be empty")
	ErrNotMember    = errors.New("user is not a member of the room")
	ErrEmptyMessage = errors.New("can't have an empty message")
	ErrBadInvite    = errors.New("invalid invite code")
)

func NewRoom(name string) (*Room, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrEmptyName
	}
	return &Room{Name: name}, nil
}

func (r *Room) IsMember(u UserID) bool {
	return slices.Contains(r.Members, u)
}

// CanJoin lets existing members through (joining stays idempotent); anyone else needs the invite code.
func (r *Room) CanJoin(u UserID, code string) error {
	if r.IsMember(u) || subtle.ConstantTimeCompare([]byte(code), []byte(r.InviteCode)) == 1 && r.InviteCode != "" {
		return nil
	}
	return ErrBadInvite
}

func (r *Room) Join(u UserID) {
	if !r.IsMember(u) {
		r.Members = append(r.Members, u)
	}
}

func (r *Room) Leave(u UserID) {
	if i := slices.Index(r.Members, u); i >= 0 {
		r.Members = slices.Delete(r.Members, i, i+1)
	}
}

func (r *Room) Post(from UserID, text string) (Message, error) {
	if !r.IsMember(from) {
		return Message{}, ErrNotMember
	}
	if strings.TrimSpace(text) == "" {
		return Message{}, ErrEmptyMessage
	}
	return Message{RoomID: r.ID, From: from, Text: text, At: time.Now()}, nil
}
