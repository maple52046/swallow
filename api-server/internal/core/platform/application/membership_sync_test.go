package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
)

// syncPlatforms is the PlatformRepository of a membership read: one Platform and the sync state
// last written for it.
type syncPlatforms struct {
	platformdomain.PlatformRepository
	platform *platformdomain.Platform
	state    platformdomain.SyncState
}

func (p *syncPlatforms) FindByID(context.Context, string) (*platformdomain.Platform, error) {
	return p.platform, nil
}

func (p *syncPlatforms) UpdateSyncState(_ context.Context, _, _ string, state platformdomain.SyncState) error {
	p.state = state
	return nil
}

// failingReaders builds a reader whose every membership read fails with err.
type failingReaders struct{ err error }

func (f failingReaders) For(context.Context, *platformdomain.Platform) (platformdomain.PlatformReader, error) {
	return failingReader(f), nil
}

type failingReader struct{ err error }

func (r failingReader) ListMembers(context.Context) ([]platformdomain.Member, error) {
	return nil, r.err
}

type membersReaders struct{ members []platformdomain.Member }

func (m membersReaders) For(context.Context, *platformdomain.Platform) (platformdomain.PlatformReader, error) {
	return m, nil
}

func (m membersReaders) ListMembers(context.Context) ([]platformdomain.Member, error) {
	return m.members, nil
}

// membershipServers is the ServerRepository of a membership sync: the Servers it lists and the
// membership last written for each.
type membershipServers struct {
	serverdomain.ServerRepository
	servers    []*serverdomain.Server
	membership map[string]*serverdomain.MembershipStatus
}

func (s *membershipServers) List(_ context.Context, filter serverdomain.ListFilter) (serverdomain.ListResult, error) {
	if filter.PlatformID != "" {
		return serverdomain.ListResult{}, nil
	}
	return serverdomain.ListResult{Servers: s.servers}, nil
}

func (s *membershipServers) SetMembership(_ context.Context, id string, membership *serverdomain.MembershipStatus) error {
	s.membership[id] = membership
	return nil
}

// The conditions a platform reports on a member reach the matched Server's membership axis.
func TestMembershipSyncRecordsTheMembersConditions(t *testing.T) {
	since := time.Date(2026, 11, 30, 1, 2, 3, 0, time.UTC)
	member := platformdomain.Member{Name: "gpu-1", Role: "worker", State: "ready", Conditions: []platformdomain.MemberCondition{
		{Type: "KernelDeadlock", Status: platformdomain.MemberConditionFalse, Reason: "KernelHasNoDeadlock", Message: "kernel has no deadlock", LastTransitionTime: &since},
	}}
	servers := &membershipServers{
		servers:    []*serverdomain.Server{{ID: "s1", Observed: serverdomain.Observed{Hostname: "gpu-1"}}},
		membership: map[string]*serverdomain.MembershipStatus{},
	}
	platforms := &syncPlatforms{platform: &platformdomain.Platform{ID: "p1", Name: "lab", IntegrationID: "int-1"}}

	report, err := NewMembershipSyncUseCase(platforms, servers, membersReaders{members: []platformdomain.Member{member}}).Execute(context.Background(), "p1")
	if err != nil || report.Error != nil {
		t.Fatalf("Execute: %v, report error %v", err, report.Error)
	}
	got := servers.membership["s1"]
	if got == nil || len(got.Conditions) != 1 {
		t.Fatalf("membership = %+v, want one condition", got)
	}
	want := serverdomain.MembershipCondition{Type: "KernelDeadlock", Status: "false", Reason: "KernelHasNoDeadlock", Message: "kernel has no deadlock", LastTransitionTime: &since}
	if c := got.Conditions[0]; c.Type != want.Type || c.Status != want.Status || c.Reason != want.Reason ||
		c.Message != want.Message || c.LastTransitionTime == nil || !c.LastTransitionTime.Equal(since) {
		t.Errorf("condition = %+v, want %+v", c, want)
	}
}

// A failed read records one redacted, actionable sentence as both the report's error and the
// Platform's sync.lastError, and keeps the cause for a caller to classify.
func TestMembershipSyncRecordsTheFailureSentence(t *testing.T) {
	readerErr := &platformdomain.ReaderError{
		Kind: platformdomain.ReaderErrorUnavailable, Detail: "Could not reach the platform API.",
		Endpoint: "https://admin:hunter2@10.0.0.5:6443?token=s3cr3t", Operation: "list nodes",
		Transport: platformdomain.TransportRefused, Err: errors.New("dial tcp 10.0.0.5:6443: connect: connection refused"),
	}
	cases := []struct {
		name  string
		cause error
		want  []string
	}{
		{"platform API failure", readerErr, []string{
			"Could not reach the platform API: the connection was refused",
			"list nodes at https://10.0.0.5:6443?token=[REDACTED]",
			"connect: connection refused",
		}},
		{"other failure", errors.New("read credential: password=hunter2 rejected"), []string{"password=[REDACTED] rejected"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			platforms := &syncPlatforms{platform: &platformdomain.Platform{ID: "p1", Name: "lab", IntegrationID: "int-1"}}
			report, err := NewMembershipSyncUseCase(platforms, nil, failingReaders{err: tc.cause}).Execute(context.Background(), "p1")
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if report.Error == nil || *report.Error != platforms.state.LastError {
				t.Fatalf("report error %v, lastError %q, want the same sentence", report.Error, platforms.state.LastError)
			}
			for _, want := range tc.want {
				if !strings.Contains(platforms.state.LastError, want) {
					t.Errorf("lastError = %q, want it to contain %q", platforms.state.LastError, want)
				}
			}
			for _, secret := range []string{"hunter2", "s3cr3t"} {
				if strings.Contains(platforms.state.LastError, secret) {
					t.Errorf("lastError = %q shows %q", platforms.state.LastError, secret)
				}
			}
			if !errors.Is(report.Err, tc.cause) || report.IntegrationID != "int-1" {
				t.Errorf("report keeps cause %v and integration %q, want %v and int-1", report.Err, report.IntegrationID, tc.cause)
			}
		})
	}
}
