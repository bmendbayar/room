package room

import "testing"

var (
	alice = &User{1, "alice"}
	bob   = &User{2, "bob"}
)

func TestNewRoom(t *testing.T) {
	if _, err := NewRoom(1, "  "); err != ErrEmptyName {
		t.Fatalf("err = %v, want ErrEmptyName", err)
	}
	r, err := NewRoom(1, " general ")
	if err != nil || r.Name != "general" {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestJoinLeave(t *testing.T) {
	r, _ := NewRoom(1, "general")

	r.Join(alice)
	r.Join(alice) // no-op
	if len(r.Members) != 1 {
		t.Fatalf("members = %d, want 1", len(r.Members))
	}

	r.Leave(alice)
	r.Leave(alice) // no-op
	if r.IsMember(alice) {
		t.Fatal("alice still a member after Leave")
	}
}

func TestPost(t *testing.T) {
	r, _ := NewRoom(1, "general")
	r.Join(alice)

	if err := r.Post(alice, "hi"); err != nil {
		t.Fatal(err)
	}
	if err := r.Post(alice, "second"); err != nil {
		t.Fatal(err)
	}
	if len(r.Messages) != 2 || r.Messages[0].ID == r.Messages[1].ID {
		t.Fatalf("want 2 messages with unique IDs, got %+v", r.Messages)
	}

	if err := r.Post(alice, "  "); err != ErrEmptyMessage {
		t.Fatalf("err = %v, want ErrEmptyMessage", err)
	}
	if err := r.Post(bob, "hey"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}

	r.Leave(alice)
	if err := r.Post(alice, "again"); err != ErrNotMember {
		t.Fatalf("err = %v, want ErrNotMember", err)
	}
}

func TestNilUser(t *testing.T) {
	r, _ := NewRoom(1, "general")

	if err := r.Join(nil); err != ErrNilUser {
		t.Fatalf("Join err = %v, want ErrNilUser", err)
	}
	if err := r.Leave(nil); err != ErrNilUser {
		t.Fatalf("Leave err = %v, want ErrNilUser", err)
	}
	if err := r.Post(nil, "hi"); err != ErrNilUser {
		t.Fatalf("Post err = %v, want ErrNilUser", err)
	}

	r.Join(alice)
	if r.IsMember(nil) {
		t.Fatal("nil user can't be a member")
	}
}
