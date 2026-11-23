package domain

import "testing"

const (
	turuu UserID = 1
	sanchir   UserID = 2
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

	r.Join(turuu)
	r.Join(turuu) // no-op
	if len(r.Members) != 1 {
		t.Fatalf("members = %d, want 1", len(r.Members))
	}

	r.Leave(sanchir) // not a member: no-op
	r.Leave(turuu)
	r.Leave(turuu) // no-op
	if r.IsMember(turuu) {
		t.Fatal("turuu still a member after Leave")
	}
}

func TestPost(t *testing.T) {
	r, _ := NewRoom("general")
	r.ID = 7
	r.Join(turuu)

	m, err := r.Post(turuu, "hi")
	if err != nil {
		t.Fatal(err)
	}
	if m.RoomID != 7 || m.From != turuu || m.Text != "hi" || m.ID != 0 || m.At.IsZero() {
		t.Fatalf("unexpected message %+v", m)
	}

	if _, err := r.Post(turuu, "  "); err != ErrEmptyMessage {
		t.Fatalf("err = %v, want ErrEmptyMessage", err)
	}
	if _, err := r.Post(sanchir, "hey"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}

	r.Leave(turuu)
	if _, err := r.Post(turuu, "again"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}
}
