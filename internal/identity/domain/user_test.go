package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNewUserValidation(t *testing.T) {
	cases := []struct {
		name, pw string
		want     error
	}{
		{"alice", "password1", nil},
		{"a_b-9", "12345678", nil},
		{"ab", "password1", ErrInvalidUsername},
		{strings.Repeat("a", 33), "password1", ErrInvalidUsername},
		{"bad name", "password1", ErrInvalidUsername},
		{"alice", "short", ErrInvalidPassword},
		{"alice", strings.Repeat("p", 73), ErrInvalidPassword},
	}
	for _, c := range cases {
		if _, err := NewUser(c.name, c.pw); !errors.Is(err, c.want) {
			t.Errorf("NewUser(%q, %d bytes) = %v, want %v", c.name, len(c.pw), err, c.want)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	u, err := NewUser("alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if u.PasswordHash == "password1" || !u.CheckPassword("password1") || u.CheckPassword("password2") {
		t.Fatal("hash/check misbehaves")
	}
}
