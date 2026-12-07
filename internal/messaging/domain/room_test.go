package domain

import "testing"

const (
	turuu   UserID = 1
	sanchir UserID = 2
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

func TestCanJoin(t *testing.T) {
	r, _ := NewRoom("general")
	r.InviteCode = "secret"
	r.Join(turuu)

	if err := r.CanJoin(sanchir, "secret"); err != nil {
		t.Fatalf("right code: err = %v", err)
	}
	for _, code := range []string{"", "wrong"} {
		if err := r.CanJoin(sanchir, code); err != ErrBadInvite {
			t.Fatalf("code %q: err = %v, want ErrBadInvite", code, err)
		}
	}
	if err := r.CanJoin(turuu, ""); err != nil { // members don't need the code again
		t.Fatalf("member: err = %v", err)
	}

	r.InviteCode = "" // a room without a code is never open
	if err := r.CanJoin(sanchir, ""); err != ErrBadInvite {
		t.Fatalf("empty code on empty invite: err = %v, want ErrBadInvite", err)
	}
}

func TestCanRemove(t *testing.T) {
	r, _ := NewRoom("general")
	const third UserID = 3
	r.Join(turuu)
	r.Join(sanchir)
	r.Join(third)
	r.Admins = []UserID{turuu, third}

	if err := r.CanRemove(turuu, sanchir); err != nil {
		t.Fatalf("admin removing member: err = %v", err)
	}
	if err := r.CanRemove(sanchir, turuu); err != ErrNotAdmin {
		t.Fatalf("member removing: err = %v, want ErrNotAdmin", err)
	}
	if err := r.CanRemove(turuu, third); err != ErrTargetAdmin {
		t.Fatalf("removing admin: err = %v, want ErrTargetAdmin", err)
	}
	if err := r.CanRemove(turuu, turuu); err != ErrTargetAdmin {
		t.Fatalf("removing self: err = %v, want ErrTargetAdmin", err)
	}
}

func TestBannedCannotJoin(t *testing.T) {
	r, _ := NewRoom("general")
	r.InviteCode = "secret"
	r.Banned = []UserID{sanchir}
	if err := r.CanJoin(sanchir, "secret"); err != ErrBanned {
		t.Fatalf("err = %v, want ErrBanned", err)
	}
	if err := r.CanJoin(turuu, "secret"); err != nil {
		t.Fatalf("unbanned user: err = %v", err)
	}
}
