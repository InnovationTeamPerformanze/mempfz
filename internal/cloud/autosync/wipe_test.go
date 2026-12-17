package autosync

import (
	"context"
	"testing"
)

type disabledPrincipalErr struct{}

func (e *disabledPrincipalErr) Error() string            { return "unauthorized: principal is disabled" }
func (e *disabledPrincipalErr) IsAuthFailure() bool      { return true }
func (e *disabledPrincipalErr) IsPolicyFailure() bool    { return false }
func (e *disabledPrincipalErr) IsPrincipalDisabled() bool { return true }

type wipeTrackingStore struct {
	*fakeLocalStore
	wiped int
}

func (s *wipeTrackingStore) WipeForDisabledAccount() error {
	s.wiped++
	return nil
}

func TestManagerWipesLocalDataOnPrincipalDisabled(t *testing.T) {
	base := newFakeLocalStore()
	ls := &wipeTrackingStore{fakeLocalStore: base}
	tr := &errTransport{pushErr: &disabledPrincipalErr{}, pullErr: &disabledPrincipalErr{}}
	mgr := New(ls, tr, DefaultConfig())

	mgr.cycle(context.Background())
	if ls.wiped != 1 {
		t.Fatalf("wipe calls = %d, want 1", ls.wiped)
	}
	st := mgr.Status()
	if st.ReasonCode != "auth_required" {
		t.Fatalf("reason code = %q, want auth_required", st.ReasonCode)
	}
	mgr.cycle(context.Background())
	if ls.wiped != 1 {
		t.Fatalf("wipe should not repeat after manager is disabled; calls=%d", ls.wiped)
	}
}

func TestPlain401DoesNotWipe(t *testing.T) {
	ls := &wipeTrackingStore{fakeLocalStore: newFakeLocalStore()}
	tr := &errTransport{pushErr: &fakeAuthErr{code: 401}, pullErr: &fakeAuthErr{code: 401}}
	mgr := New(ls, tr, DefaultConfig())
	mgr.cycle(context.Background())
	if ls.wiped != 0 {
		t.Fatalf("plain 401 must not wipe local data; wipe calls=%d", ls.wiped)
	}
}
