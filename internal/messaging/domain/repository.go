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
	// CreateRoom also saves r.Members, with r.Admins marked as admins.
	CreateRoom(ctx context.Context, r *Room) error
	Room(ctx context.Context, id RoomID) (*Room, error)
	// Rooms lists the rooms u has joined, with ID and Name only; Members is left nil.
	Rooms(ctx context.Context, u UserID) ([]Room, error)
	// shortcut: users belong to the future identity context; move this there when it exists.
	UserName(ctx context.Context, u UserID) (string, error)
	AddMember(ctx context.Context, roomID RoomID, u UserID) error
	// Ban removes u from the room and blocks them from rejoining; banning twice is fine.
	Ban(ctx context.Context, roomID RoomID, u UserID) error
	RemoveMember(ctx context.Context, roomID RoomID, u UserID) error
	AppendMessage(ctx context.Context, m Message) (Message, error)
	Messages(ctx context.Context, roomID RoomID, before MessageID, limit int) ([]Message, error)
}
