package domain

import (
	"context"
	"errors"
)

var (
	ErrRoomNotFound = errors.New("room not found")
	ErrUserNotFound = errors.New("user not found")
)

type Repository interface {
	CreateRoom(ctx context.Context, r *Room) error
	Room(ctx context.Context, id RoomID) (*Room, error)
	AddMember(ctx context.Context, roomID RoomID, u UserID) error
	RemoveMember(ctx context.Context, roomID RoomID, u UserID) error
	AppendMessage(ctx context.Context, m Message) (Message, error)
	Messages(ctx context.Context, roomID RoomID, before MessageID, limit int) ([]Message, error)
}
