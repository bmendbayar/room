package domain

import "testing"

const (
	alice UserID = 1
	bob   UserID = 2
)

func TestNewRoom(t *testing.T) {
	if _, err := NewRoom("  "); err != ErrEmptyName {
		t.Fatalf("err = %v, want ErrEmptyName", err)
	}
	r, err := NewRoom(" general ")
	if err != nil || r.Name != "general" {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestJoinLeave(t *testing.T) {
	r, _ := NewRoom("general")

	r.Join(alice)
	r.Join(alice) // no-op
	if len(r.Members) != 1 {
		t.Fatalf("members = %d, want 1", len(r.Members))
	}

	r.Leave(bob) // not a member: no-op
	r.Leave(alice)
	r.Leave(alice) // no-op
	if r.IsMember(alice) {
		t.Fatal("alice still a member after Leave")
	}
}

func TestPost(t *testing.T) {
	r, _ := NewRoom("general")
	r.ID = 7
	r.Join(alice)

	m, err := r.Post(alice, "hi")
	if err != nil {
		t.Fatal(err)
	}
	if m.RoomID != 7 || m.From != alice || m.Text != "hi" || m.ID != 0 || m.At.IsZero() {
		t.Fatalf("unexpected message %+v", m)
	}

	if _, err := r.Post(alice, "  "); err != ErrEmptyMessage {
		t.Fatalf("err = %v, want ErrEmptyMessage", err)
	}
	if _, err := r.Post(bob, "hey"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}

	r.Leave(alice)
	if _, err := r.Post(alice, "again"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}
}
