package hosted

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type memberKey struct{ workspace, user string }

type records struct {
	duringRead func()
	session    Session
	members    map[memberKey]Membership
	tickets    map[Target]Target
	offline    string
	reads      []Target
}

func example() *records {
	a, b := Target{"alpha", "WNG-1"}, Target{"beta", "WNG-1"}
	return &records{
		session: Session{"alice", true, time.Now().Add(time.Hour)},
		members: map[memberKey]Membership{
			{"alpha", "alice"}: {"alpha", "alice", Owner, true},
			{"beta", "bob"}:    {"beta", "bob", Owner, true},
		},
		tickets: map[Target]Target{a: a, b: b},
	}
}

// Return data alongside errors to ensure a partial or stale result never wins.
func (r *records) fault(lookup string) error {
	if r.offline == lookup {
		return errors.New("private storage detail")
	}
	return nil
}

func (r *records) CurrentSession(context.Context) (Session, error) {
	return r.session, r.fault("session")
}

func (r *records) Membership(_ context.Context, workspace, user string) (Membership, error) {
	return r.members[memberKey{workspace, user}], r.fault("membership")
}

func (r *records) Ticket(_ context.Context, workspace, ticket string) (Target, error) {
	key := Target{workspace, ticket}
	r.reads = append(r.reads, key)
	if r.duringRead != nil {
		r.duringRead()
	}
	return r.tickets[key], r.fault("ticket")
}

func TestRolePermissions(t *testing.T) {
	t.Parallel()
	work, item := Target{WorkspaceID: "alpha"}, Target{"alpha", "WNG-1"}
	for _, tc := range []struct {
		role                Role
		read, write, manage bool
	}{
		{Viewer, true, false, false},
		{Member, true, true, false},
		{Owner, true, true, true},
		{"", false, false, false},
		{"administrator", false, false, false},
	} {
		t.Run(string(tc.role), func(t *testing.T) {
			r := example()
			r.members[memberKey{"alpha", "alice"}] = Membership{"alpha", "alice", tc.role, true}
			for _, action := range []struct {
				op     Operation
				target Target
				allow  bool
			}{
				{ReadWorkspace, work, tc.read}, {ReadTicket, item, tc.read},
				{CreateTicket, work, tc.write}, {EditTicket, item, tc.write},
				{ManageMembers, work, tc.manage},
				{"", work, false}, {"ticket.run", item, false}, {"ticket.accept", item, false},
				{"ticket.publish", item, false}, {"billing.charge", work, false},
				{EditTicket, work, false}, {ReadTicket, work, false},
				{ManageMembers, item, false}, {CreateTicket, item, false}, {ReadWorkspace, item, false},
			} {
				err := Authorize(t.Context(), r, action.op, action.target)
				if action.allow && err != nil || !action.allow && err != ErrDenied {
					t.Errorf("%s on %+v: %v", action.op, action.target, err)
				}
			}
		})
	}
}

func TestWorkspaceBoundariesAndRevocation(t *testing.T) {
	t.Parallel()
	r := example()
	a, b := Target{"alpha", "WNG-1"}, Target{"beta", "WNG-1"}
	check := func(op Operation, target Target, want error) {
		t.Helper()
		if err := Authorize(t.Context(), r, op, target); err != want {
			t.Fatalf("%s on %+v: got %v, want %v", op, target, err, want)
		}
	}
	check(EditTicket, a, nil)
	check(ReadTicket, b, ErrDenied)
	check(ReadTicket, Target{"beta", "WNG-999"}, ErrDenied)
	check(CreateTicket, Target{WorkspaceID: "beta"}, ErrDenied)
	if len(r.reads) != 1 || r.reads[0] != a {
		t.Fatal("read another workspace before checking membership")
	}

	key := memberKey{"beta", "alice"}
	r.members[key] = Membership{"beta", "alice", Viewer, true}
	check(ReadTicket, b, nil)
	check(EditTicket, b, ErrDenied)
	if len(r.reads) != 2 || r.reads[1] != b {
		t.Fatal("wrong workspace for the shared ticket number")
	}
	check(ReadTicket, Target{"beta", "WNG-999"}, ErrDenied)

	r.members[key] = Membership{"beta", "alice", Owner, false}
	check(ReadTicket, b, ErrDenied)
	check(ManageMembers, Target{WorkspaceID: "beta"}, ErrDenied)
	check(ReadTicket, a, nil)
	r.session.Active = false
	check(ReadTicket, a, ErrDenied)
	r.session = Session{"bob", true, time.Now().Add(time.Hour)}
	check(ReadTicket, a, ErrDenied)
	check(EditTicket, b, nil)
	delete(r.members, memberKey{"beta", "bob"})
	check(EditTicket, b, ErrDenied)
}

func TestMissingOrInconsistentRecords(t *testing.T) {
	t.Parallel()
	want := Target{"alpha", "WNG-1"}
	key := memberKey{"alpha", "alice"}
	for name, change := range map[string]func(*records){
		"no session": func(r *records) { r.session = Session{} },
		"empty user": func(r *records) {
			r.session.UserID = ""
			r.members[memberKey{"alpha", ""}] = Membership{"alpha", "", Owner, true}
		},
		"expired":         func(r *records) { r.session.ExpiresAt = time.Now().Add(-time.Minute) },
		"missing expiry":  func(r *records) { r.session.ExpiresAt = time.Time{} },
		"wrong workspace": func(r *records) { r.members[key] = Membership{"beta", "alice", Owner, true} },
		"wrong user":      func(r *records) { r.members[key] = Membership{"alpha", "bob", Owner, true} },
		"foreign ticket":  func(r *records) { r.tickets[want] = Target{"beta", "WNG-1"} },
		"wrong ticket":    func(r *records) { r.tickets[want] = Target{"alpha", "WNG-2"} },
	} {
		t.Run(name, func(t *testing.T) {
			r := example()
			change(r)
			if err := Authorize(t.Context(), r, ReadTicket, want); err != ErrDenied {
				t.Fatal(err)
			}
		})
	}
	// Even a matching record must not make an empty ID a wildcard.
	for _, id := range []string{"", " ", " alpha"} {
		r := example()
		r.members[memberKey{id, "alice"}] = Membership{id, "alice", Owner, true}
		if err := Authorize(t.Context(), r, ReadWorkspace, Target{WorkspaceID: id}); err != ErrDenied {
			t.Fatalf("accepted %q", id)
		}
	}
}

func TestUnavailableFailsClosed(t *testing.T) {
	t.Parallel()
	item := Target{"alpha", "WNG-1"}
	for _, lookup := range []string{"session", "membership", "ticket"} {
		r := example()
		r.offline = lookup
		if err := Authorize(t.Context(), r, EditTicket, item); err != ErrUnavailable {
			t.Fatalf("%s: %v", lookup, err)
		}
	}
	if err := Authorize(t.Context(), nil, ReadTicket, item); err != ErrUnavailable {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Authorize(ctx, example(), ReadTicket, item); err != ErrUnavailable {
		t.Fatal(err)
	}
}

func TestSessionEndsDuringLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		item := Target{"alpha", "WNG-1"}
		r := example()
		r.duringRead = func() { time.Sleep(time.Hour) } // advance the test clock to the expiry boundary
		if err := Authorize(t.Context(), r, EditTicket, item); err != ErrDenied {
			t.Fatal(err)
		}
		r = example()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r.duringRead = cancel
		if err := Authorize(ctx, r, EditTicket, item); err != ErrUnavailable {
			t.Fatal(err)
		}
	})
}
