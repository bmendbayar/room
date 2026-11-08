package domain

import (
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
}

var (
	ErrEmptyName    = errors.New("room name can't be empty")
	ErrNotMember    = errors.New("user is not a member of the room")
	ErrEmptyMessage = errors.New("can't have an empty message")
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
