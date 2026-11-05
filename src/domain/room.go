package room

import (
	"errors"
	"slices"
	"strings"
	"time"
)

type User struct {
	ID   uint64
	Name string
}

type Message struct {
	ID   uint64
	From *User
	Text string
	At   time.Time
}

type Room struct {
	ID        uint64
	Name      string
	Members   []*User
	Messages  []Message
	lastMsgID uint64
}

var ErrEmptyName = errors.New("room name can't be empty")

func NewRoom(id uint64, name string) (*Room, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrEmptyName
	}
	return &Room{ID: id, Name: name}, nil
}

var ErrNilUser = errors.New("user can't be nil")

func (r *Room) IsMember(u *User) bool {
	if u == nil {
		return false
	}
	for _, m := range r.Members {
		if m.ID == u.ID {
			return true
		}
	}
	return false
}

func (r *Room) Join(u *User) error {
	if u == nil {
		return ErrNilUser
	}
	if !r.IsMember(u) {
		r.Members = append(r.Members, u)
	}
	return nil
}

func (r *Room) Leave(u *User) error {
	if u == nil {
		return ErrNilUser
	}
	for i, m := range r.Members {
		if m.ID == u.ID {
			r.Members = slices.Delete(r.Members, i, i+1)
			break
		}
	}
	return nil
}

var (
	ErrNotMember    = errors.New("user is not a member of the room")
	ErrEmptyMessage = errors.New("can't have an empty message")
)

func (r *Room) Post(u *User, text string) error {
	if u == nil {
		return ErrNilUser
	}
	if !r.IsMember(u) {
		return ErrNotMember
	}
	if strings.TrimSpace(text) == "" {
		return ErrEmptyMessage
	}
	r.lastMsgID++
	r.Messages = append(r.Messages, Message{ID: r.lastMsgID, From: u, Text: text, At: time.Now()})
	return nil
}
