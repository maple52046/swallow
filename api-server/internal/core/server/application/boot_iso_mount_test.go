package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/core/store"
	"github.com/maple52046/swallow/internal/core/store/storetest"
)

const (
	mountPassword = "s3cret-bmc-password"
	mountHostUUID = "7DD64000-D6C1-11EF-8000-74563CBCFD7D"
)

var mountNow = time.Date(2027, 1, 2, 2, 0, 0, 0, time.UTC)

// fakeMounts is an in-memory BootISOMountStore. history keeps every value written, so a test can
// check what was ever stored.
type fakeMounts struct {
	mu      sync.Mutex
	mounts  map[string]serverdomain.BootISOMount
	history []serverdomain.BootISOMount
	// outsideTx is set when SetServer runs outside a transaction.
	outsideTx bool
}

func newFakeMounts(mounts ...serverdomain.BootISOMount) *fakeMounts {
	f := &fakeMounts{mounts: map[string]serverdomain.BootISOMount{}}
	for _, mount := range mounts {
		f.mounts[mount.ID] = mount
	}
	return f
}

func (f *fakeMounts) get(id string) serverdomain.BootISOMount {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mounts[id]
}

func (f *fakeMounts) Create(_ context.Context, mount *serverdomain.BootISOMount) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, other := range f.mounts {
		if other.Status == serverdomain.BootISOMountRunning && other.BMCAddress == mount.BMCAddress {
			return serverdomain.ErrBootISOMountRunning
		}
	}
	f.mounts[mount.ID] = *mount
	f.history = append(f.history, *mount)
	return nil
}

func (f *fakeMounts) Update(_ context.Context, mount *serverdomain.BootISOMount) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored, ok := f.mounts[mount.ID]
	if !ok || stored.Status != serverdomain.BootISOMountRunning {
		return nil
	}
	updated := *mount
	updated.ServerID = stored.ServerID
	f.mounts[mount.ID] = updated
	f.history = append(f.history, updated)
	return nil
}

func (f *fakeMounts) InterruptStale(_ context.Context, before time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, mount := range f.mounts {
		if mount.Status == serverdomain.BootISOMountRunning && !mount.StartedAt.After(before) {
			mount.Status, mount.Failure = serverdomain.BootISOMountFailed, serverdomain.InterruptedBootISOMount()
			f.mounts[id] = mount
		}
	}
	return nil
}

func (f *fakeMounts) CountRunning(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, mount := range f.mounts {
		if mount.Status == serverdomain.BootISOMountRunning {
			count++
		}
	}
	return count, nil
}

func (f *fakeMounts) ListByISO(_ context.Context, isoID string, since time.Time) ([]*serverdomain.BootISOMount, error) {
	return f.list(func(m serverdomain.BootISOMount) bool { return m.ISOID == isoID && !m.StartedAt.Before(since) }), nil
}

func (f *fakeMounts) ListUnrecognized(_ context.Context, integrationID string, since time.Time) ([]*serverdomain.BootISOMount, error) {
	return f.list(func(m serverdomain.BootISOMount) bool {
		return m.ServerID == "" && m.AppliedAt != nil && !m.AppliedAt.Before(since) && (integrationID == "" || m.IntegrationID == integrationID)
	}), nil
}

// list returns the matching mounts, the latest started first; the tests' mounts are applied in the
// order they started.
func (f *fakeMounts) list(keep func(serverdomain.BootISOMount) bool) []*serverdomain.BootISOMount {
	f.mu.Lock()
	defer f.mu.Unlock()
	var mounts []*serverdomain.BootISOMount
	for _, mount := range f.mounts {
		if keep(mount) {
			copied := mount
			mounts = append(mounts, &copied)
		}
	}
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].StartedAt.After(mounts[j].StartedAt) })
	return mounts
}

func (f *fakeMounts) SetServer(ctx context.Context, ids []string, serverID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outsideTx = f.outsideTx || !store.InTransaction(ctx)
	for _, id := range ids {
		if mount := f.mounts[id]; mount.ServerID == "" {
			mount.ServerID = serverID
			f.mounts[id] = mount
		}
	}
	return nil
}

func (f *fakeMounts) CountHolding(context.Context, string, time.Time, time.Time) (int, error) {
	return 0, errors.New("not used by the server context")
}

// bmcError is a controller error with the BMC's own explanation.
type bmcError struct {
	sentinel error
	detail   string
}

func (e bmcError) Error() string  { return e.detail }
func (e bmcError) Unwrap() error  { return e.sentinel }
func (e bmcError) Detail() string { return e.detail }

type mountFixture struct {
	uc      *BootISOMountUseCase
	mounts  *fakeMounts
	redfish *fakeRedfish
}

func newMountFixture(t *testing.T, servers ...*serverdomain.Server) mountFixture {
	t.Helper()
	repo := &bootMediaRepo{servers: map[string]*serverdomain.Server{}}
	for _, server := range servers {
		repo.servers[server.ID] = server
	}
	redfish := &fakeRedfish{
		mode:  "Once",
		host:  serverdomain.BMCHost{UUID: mountHostUUID, PoweredOff: true},
		state: serverdomain.BootMediaState{MediaInserted: true, OverrideReady: true},
	}
	mounts := newFakeMounts()
	uc := NewBootISOMountUseCase(mounts, repo, redfish, fakeISOs{})
	uc.now = func() time.Time { return mountNow }
	ids := 0
	uc.newID = func() string { ids++; return fmt.Sprintf("mount-%d", ids) }
	uc.resetCheck = 0
	t.Cleanup(func() { _ = uc.Close(context.Background()) })
	return mountFixture{uc: uc, mounts: mounts, redfish: redfish}
}

func mountInput() StartBootISOMountInput {
	return StartBootISOMountInput{ISOID: "iso-a", BMCAddress: "https://10.0.0.5", Username: "admin", Password: mountPassword, RequestedBy: "alice"}
}

// finish starts the mount and waits for its goroutine to end.
func (f mountFixture) finish(t *testing.T, input StartBootISOMountInput) serverdomain.BootISOMount {
	t.Helper()
	accepted, err := f.uc.Start(context.Background(), input)
	if err != nil {
		t.Fatalf("Start error = %v", err)
	}
	if accepted.Status != serverdomain.BootISOMountRunning || accepted.Phase != serverdomain.BootMediaPhaseProbing {
		t.Errorf("Start = %+v, want it running and probing", accepted)
	}
	f.uc.running.Wait()
	return f.mounts.get(accepted.ID)
}

func TestBootISOMountBootsTheMachine(t *testing.T) {
	f := newMountFixture(t)
	mount := f.finish(t, mountInput())

	if mount.Status != serverdomain.BootISOMountSucceeded || mount.Failure != nil || mount.FinishedAt == nil || mount.AppliedAt == nil {
		t.Fatalf("mount = %+v, want succeeded, applied, and finished", mount)
	}
	if mount.BMCAddress != "10.0.0.5" || mount.IntegrationID != "integration-1" || mount.HostUUID != mountHostUUID ||
		mount.BootOverride != "Once" || mount.RequestedBy != "alice" {
		t.Errorf("mount = %+v, want the facts recognizing the Server needs", mount)
	}
	if want := []string{"host", "apply", "reset", "read"}; !slices.Equal(f.redfish.calls, want) {
		t.Errorf("BMC calls = %v, want %v", f.redfish.calls, want)
	}
	var phases []serverdomain.BootMediaPhase
	for _, stored := range f.mounts.history {
		if len(phases) == 0 || phases[len(phases)-1] != stored.Phase {
			phases = append(phases, stored.Phase)
		}
	}
	want := []serverdomain.BootMediaPhase{"probing", "mounting", "settling", "directing", "verifying", "restarting"}
	if !slices.Equal(phases, want) {
		t.Errorf("recorded phases = %v, want %v", phases, want)
	}
}

// Whatever swallow must know before it changes a BMC is checked before it changes it.
func TestBootISOMountRefusesBeforeChangingAnything(t *testing.T) {
	enrolled := physicalServer("srv-1")
	enrolled.Hardware.SystemUUID = strings.ToLower(mountHostUUID)
	gone := physicalServer("srv-2")
	gone.Hardware.SystemUUID, gone.Absent = mountHostUUID, true

	tests := []struct {
		name    string
		servers []*serverdomain.Server
		setup   func(*fakeRedfish)
		restart bool
		want    serverdomain.BootISOMountFailureCode
		// reason is the BMC's own explanation, which the message must carry.
		reason string
	}{
		{name: "running machine", setup: func(f *fakeRedfish) { f.host.PoweredOff = false }, want: serverdomain.BootISOMountHostRunning},
		{name: "existing Server whose UUID differs in case", servers: []*serverdomain.Server{enrolled}, want: serverdomain.BootISOMountServerExists},
		{name: "existing Server even with a restart agreed", servers: []*serverdomain.Server{enrolled}, restart: true,
			setup: func(f *fakeRedfish) { f.host.PoweredOff = false }, want: serverdomain.BootISOMountServerExists},
		{name: "unreachable BMC", setup: func(f *fakeRedfish) { f.hostErr = bmcError{serverdomain.ErrBMCUnreachable, "No route."} },
			want: serverdomain.BootISOMountBMCUnreachable, reason: "No route."},
		{name: "BMC without a virtual CD", setup: func(f *fakeRedfish) { f.hostErr = bmcError{serverdomain.ErrBootMediaUnsupported, "No virtual CD."} },
			want: serverdomain.BootISOMountUnsupported, reason: "No virtual CD."},
		{name: "a Server that left the provisioner may enroll again", servers: []*serverdomain.Server{gone}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newMountFixture(t, tc.servers...)
			if tc.setup != nil {
				tc.setup(f.redfish)
			}
			input := mountInput()
			input.RestartRunning = tc.restart
			mount := f.finish(t, input)
			if tc.want == "" {
				if mount.Status != serverdomain.BootISOMountSucceeded {
					t.Fatalf("mount = %+v, want succeeded", mount)
				}
				return
			}
			if mount.Status != serverdomain.BootISOMountFailed || mount.Failure == nil || mount.Failure.Code != tc.want || mount.AppliedAt != nil {
				t.Fatalf("mount = %+v (failure %+v), want %s and nothing applied", mount, mount.Failure, tc.want)
			}
			if !strings.Contains(mount.Failure.Message, tc.reason) {
				t.Errorf("message = %q, want the BMC's reason %q", mount.Failure.Message, tc.reason)
			}
			if want := []string{"host"}; !slices.Equal(f.redfish.calls, want) {
				t.Errorf("BMC calls = %v, want only %v", f.redfish.calls, want)
			}
		})
	}
}

func TestBootISOMountRestartsARunningMachineWhenAgreed(t *testing.T) {
	f := newMountFixture(t)
	f.redfish.host.PoweredOff = false
	input := mountInput()
	input.RestartRunning = true
	if mount := f.finish(t, input); mount.Status != serverdomain.BootISOMountSucceeded || !slices.Contains(f.redfish.calls, "reset") {
		t.Errorf("mount = %+v with calls %v, want succeeded after a restart", mount, f.redfish.calls)
	}
}

func TestBootISOMountMountsAgainWhenTheRestartDropsTheISO(t *testing.T) {
	f := newMountFixture(t)
	f.redfish.afterReset = &serverdomain.BootMediaState{}
	mount := f.finish(t, mountInput())
	if mount.Status != serverdomain.BootISOMountSucceeded || f.redfish.calls[len(f.redfish.calls)-1] != "mount" {
		t.Errorf("mount = %+v with calls %v, want succeeded after mounting again", mount, f.redfish.calls)
	}
}

// A mount that fails after the BMC confirmed the ISO keeps AppliedAt: the machine boots the ISO, so
// its Server must still be recognized.
func TestBootISOMountFailures(t *testing.T) {
	rejected := &serverdomain.BootMediaError{Err: serverdomain.ErrBootMediaRejected}
	tests := []struct {
		name        string
		setup       func(*fakeRedfish)
		want        serverdomain.BootISOMountFailureCode
		wantApplied bool
	}{
		{name: "the BMC refuses the ISO", setup: func(f *fakeRedfish) { f.applyErr = rejected }, want: serverdomain.BootISOMountRejected},
		{name: "the BMC drops the ISO and refuses it again", setup: func(f *fakeRedfish) {
			f.afterReset, f.mountErr = &serverdomain.BootMediaState{}, rejected
		}, want: serverdomain.BootISOMountRejected, wantApplied: true},
		{name: "an unexpected error", setup: func(f *fakeRedfish) { f.applyErr = errors.New("boom") }, want: serverdomain.BootISOMountInternal},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newMountFixture(t)
			tc.setup(f.redfish)
			mount := f.finish(t, mountInput())
			if mount.Status != serverdomain.BootISOMountFailed || mount.Failure == nil || mount.Failure.Code != tc.want || (mount.AppliedAt != nil) != tc.wantApplied {
				t.Errorf("mount = %+v (failure %+v), want %s with applied=%v", mount, mount.Failure, tc.want, tc.wantApplied)
			}
		})
	}
}

// Close ends a mount that is waiting, records why, and refuses new ones.
func TestBootISOMountCloseInterrupts(t *testing.T) {
	f := newMountFixture(t)
	f.uc.resetCheck = time.Hour
	restarted := make(chan struct{})
	f.redfish.onReset = func() { close(restarted) }
	accepted, err := f.uc.Start(context.Background(), mountInput())
	if err != nil {
		t.Fatalf("Start error = %v", err)
	}
	<-restarted
	if err := f.uc.Close(context.Background()); err != nil {
		t.Fatalf("Close error = %v", err)
	}
	mount := f.mounts.get(accepted.ID)
	if mount.Failure == nil || mount.Failure.Code != serverdomain.BootISOMountInterrupted || mount.AppliedAt == nil {
		t.Errorf("mount = %+v (failure %+v), want interrupted with AppliedAt kept", mount, mount.Failure)
	}
	if _, err := f.uc.Start(context.Background(), mountInput()); err == nil {
		t.Error("Start after Close succeeded, want a refusal")
	}
}

func TestBootISOMountTimesOut(t *testing.T) {
	f := newMountFixture(t)
	f.uc.resetCheck, f.uc.timeout = time.Hour, 20*time.Millisecond
	mount := f.finish(t, mountInput())
	if mount.Failure == nil || mount.Failure.Code != serverdomain.BootISOMountBMCUnreachable || !strings.Contains(mount.Failure.Message, "did not finish") {
		t.Errorf("failure = %+v, want bmc_unreachable saying it did not finish", mount.Failure)
	}
}

func TestBootISOMountStartRefusals(t *testing.T) {
	onBMC := physicalServer("srv-1")
	onBMC.Redfish = &serverdomain.RedfishCapability{Support: serverdomain.RedfishSupported, ServiceRoot: "https://10.0.0.5/redfish/v1"}
	running := serverdomain.BootISOMount{ID: "old", ISOID: "iso-b", BMCAddress: "10.0.0.5", Status: serverdomain.BootISOMountRunning, StartedAt: mountNow.Add(-time.Minute)}
	abandoned := running
	abandoned.StartedAt = mountNow.Add(-serverdomain.BootISOMountStaleAfter)

	tests := []struct {
		name    string
		servers []*serverdomain.Server
		mounts  []serverdomain.BootISOMount
		isos    fakeISOs
		change  func(*StartBootISOMountInput)
		want    error
	}{
		{name: "invalid address", change: func(in *StartBootISOMountInput) { in.BMCAddress = "http://10.0.0.5" }, want: serverdomain.ErrInvalidBootISOMount},
		{name: "no username", change: func(in *StartBootISOMountInput) { in.Username = " " }, want: serverdomain.ErrInvalidBootISOMount},
		{name: "no password", change: func(in *StartBootISOMountInput) { in.Password = "" }, want: serverdomain.ErrInvalidBootISOMount},
		{name: "unknown Boot ISO", change: func(in *StartBootISOMountInput) { in.ISOID = "iso-gone" }, want: serverdomain.ErrBootISOUnknown},
		{name: "Boot ISO without a URL", isos: fakeISOs{noURL: true}, want: serverdomain.ErrBootMediaNotConfigured},
		{name: "BMC of an existing Server", servers: []*serverdomain.Server{onBMC}, want: serverdomain.ErrBootISOMountServerExists},
		{name: "mount running on the BMC", mounts: []serverdomain.BootISOMount{running}, want: serverdomain.ErrBootISOMountRunning},
		{name: "abandoned mount does not hold the BMC", mounts: []serverdomain.BootISOMount{abandoned}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newMountFixture(t, tc.servers...)
			f.uc.isos = tc.isos
			for _, mount := range tc.mounts {
				f.mounts.mounts[mount.ID] = mount
			}
			input := mountInput()
			if tc.change != nil {
				tc.change(&input)
			}
			_, err := f.uc.Start(context.Background(), input)
			f.uc.running.Wait()
			if !errors.Is(err, tc.want) {
				t.Fatalf("Start error = %v, want %v", err, tc.want)
			}
			if tc.want != nil && len(f.redfish.calls) != 0 {
				t.Errorf("BMC calls = %v, want none after a refusal", f.redfish.calls)
			}
		})
	}

	t.Run("too many running", func(t *testing.T) {
		f := newMountFixture(t)
		for i := range serverdomain.MaxRunningBootISOMounts {
			mount := running
			mount.ID, mount.BMCAddress = fmt.Sprintf("old-%d", i), fmt.Sprintf("10.0.1.%d", i)
			f.mounts.mounts[mount.ID] = mount
		}
		if _, err := f.uc.Start(context.Background(), mountInput()); !errors.Is(err, serverdomain.ErrTooManyBootISOMounts) {
			t.Errorf("Start error = %v, want ErrTooManyBootISOMounts", err)
		}
	})
}

// The BMC account reaches only the BMC: not the store, the published item, or the log, on success
// or on failure.
func TestBootISOMountNeverKeepsThePassword(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	for name, setup := range map[string]func(*fakeRedfish){
		"success": func(*fakeRedfish) {},
		"failure": func(f *fakeRedfish) {
			f.applyErr = &serverdomain.BootMediaError{Err: serverdomain.ErrBootMediaRejected}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMountFixture(t)
			setup(f.redfish)
			mount := f.finish(t, mountInput())
			if f.redfish.endpoint.Username != "admin" || f.redfish.endpoint.Password != mountPassword {
				t.Fatalf("the BMC was called as %q, want the request's account", f.redfish.endpoint.Username)
			}
			item, err := json.Marshal(ToBootISOMountItem(mount))
			if err != nil {
				t.Fatal(err)
			}
			for place, text := range map[string]string{"store": fmt.Sprintf("%+v", f.mounts.history), "item": string(item), "log": logged.String()} {
				if strings.Contains(text, mountPassword) {
					t.Errorf("the %s holds the BMC password: %s", place, text)
				}
			}
		})
	}
}

func TestBootISOMountList(t *testing.T) {
	f := newMountFixture(t)
	for id, started := range map[string]time.Time{
		"fresh": mountNow.Add(-time.Minute), "abandoned": mountNow.Add(-time.Hour), "expired": mountNow.Add(-25 * time.Hour),
	} {
		f.mounts.mounts[id] = serverdomain.BootISOMount{ID: id, ISOID: "iso-a", Status: serverdomain.BootISOMountRunning, StartedAt: started}
	}
	mounts, err := f.uc.List(context.Background(), "iso-a")
	if err != nil {
		t.Fatalf("List error = %v", err)
	}
	if len(mounts) != 2 || mounts[0].ID != "fresh" || mounts[1].ID != "abandoned" {
		t.Fatalf("List = %+v, want fresh then abandoned", mounts)
	}
	if mounts[0].Status != serverdomain.BootISOMountRunning || mounts[1].Failure == nil || mounts[1].Failure.Code != serverdomain.BootISOMountInterrupted {
		t.Errorf("List = %+v, want the abandoned one interrupted", mounts)
	}
	f.uc.isos = fakeISOs{noURL: true}
	if _, err := f.uc.List(context.Background(), "iso-a"); err != nil {
		t.Errorf("List of an ISO that is not served error = %v, want its mounts", err)
	}
	if _, err := f.uc.List(context.Background(), "iso-gone"); !errors.Is(err, serverdomain.ErrBootISOUnknown) {
		t.Errorf("List of an unknown ISO error = %v, want ErrBootISOUnknown", err)
	}
}

// addressEndpoints answers every Server with one BMC address, or an error, and counts the calls.
type addressEndpoints struct {
	address string
	err     error
	calls   int
}

func (e *addressEndpoints) BootMediaEndpoint(context.Context, *serverdomain.Server) (*serverdomain.BootMediaEndpoint, error) {
	e.calls++
	if e.err != nil {
		return nil, e.err
	}
	return &serverdomain.BootMediaEndpoint{Method: serverdomain.BootMediaMethodRedfish, BMC: &serverdomain.BMCEndpoint{Address: e.address}}, nil
}

func appliedMount(id string, change func(*serverdomain.BootISOMount)) serverdomain.BootISOMount {
	applied := mountNow.Add(4 * time.Minute)
	mount := serverdomain.BootISOMount{
		ID: id, ISOID: "iso-a", IntegrationID: "integration-1", BMCAddress: "10.0.0.5", HostUUID: mountHostUUID,
		Status: serverdomain.BootISOMountSucceeded, StartedAt: mountNow, AppliedAt: &applied, BootOverride: "Once",
	}
	if change != nil {
		change(&mount)
	}
	return mount
}

func newServer(change func(*serverdomain.Server)) *serverdomain.Server {
	server := physicalServer("srv-new")
	server.Source.IntegrationID = "integration-1"
	server.CreatedAt = mountNow.Add(10 * time.Minute)
	server.Hardware.SystemUUID = strings.ToLower(mountHostUUID)
	if change != nil {
		change(server)
	}
	return server
}

func TestBootISOMountAdoption(t *testing.T) {
	noUUID := func(s *serverdomain.Server) { s.Hardware.SystemUUID = "" }
	tests := []struct {
		name      string
		mount     func(*serverdomain.BootISOMount)
		server    func(*serverdomain.Server)
		endpoints addressEndpoints
		want      bool
		wantErr   error
		wantCalls int
	}{
		{name: "same UUID needs no BMC address", want: true},
		{name: "no UUID, same BMC", server: noUUID, endpoints: addressEndpoints{address: "10.0.0.5"}, want: true, wantCalls: 1},
		{name: "the BMC reported no UUID, same BMC", mount: func(m *serverdomain.BootISOMount) { m.HostUUID = "" },
			endpoints: addressEndpoints{address: "10.0.0.5"}, want: true, wantCalls: 1},
		{name: "no UUID, other BMC", server: noUUID, endpoints: addressEndpoints{address: "10.0.0.6"}, wantCalls: 1},
		{name: "no UUID, no BMC known", server: noUUID, endpoints: addressEndpoints{err: serverdomain.ErrNoBMC}, wantCalls: 1},
		{name: "no UUID, provisioner unreachable", server: noUUID, endpoints: addressEndpoints{err: serverdomain.ErrBMCConnectionUnavailable},
			wantErr: serverdomain.ErrBMCConnectionUnavailable, wantCalls: 1},
		{name: "other UUID on the same BMC", server: func(s *serverdomain.Server) { s.Hardware.SystemUUID = "11111111-2222-3333-4444-555555555555" },
			endpoints: addressEndpoints{address: "10.0.0.5"}},
		{name: "other provisioner", server: func(s *serverdomain.Server) { s.Source.IntegrationID = "integration-2" }},
		{name: "Server known before the mount", server: func(s *serverdomain.Server) { s.CreatedAt = mountNow.Add(-time.Minute) }},
		{name: "absent Server", server: func(s *serverdomain.Server) { s.Absent = true }},
		{name: "mount that applied nothing", mount: func(m *serverdomain.BootISOMount) { m.AppliedAt = nil }},
		{name: "mount past the retention", mount: func(m *serverdomain.BootISOMount) {
			old := mountNow.Add(-24 * time.Hour)
			m.StartedAt, m.AppliedAt = old, &old
		}},
		{name: "mount that failed after it was applied", mount: func(m *serverdomain.BootISOMount) {
			m.Status, m.Failure = serverdomain.BootISOMountFailed, serverdomain.InterruptedBootISOMount()
		}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := newServer(tc.server)
			repo := &bootMediaRepo{servers: map[string]*serverdomain.Server{server.ID: server}}
			mounts := newFakeMounts(appliedMount("mount-1", tc.mount))
			endpoints := tc.endpoints
			uc := NewBootISOMountAdoption(mounts, repo, repo, &endpoints, &storetest.Transactor{})
			uc.now = func() time.Time { return mountNow.Add(15 * time.Minute) }

			got, err := uc.Adopt(context.Background(), server.ID)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("Adopt = %v, %v; want %v, %v", got, err, tc.want, tc.wantErr)
			}
			if endpoints.calls != tc.wantCalls {
				t.Errorf("provisioner calls = %d, want %d", endpoints.calls, tc.wantCalls)
			}
			setting := repo.servers[server.ID].BootMedia
			if !tc.want {
				if setting != nil || mounts.get("mount-1").ServerID != "" {
					t.Errorf("setting = %+v, mount Server = %q; want neither", setting, mounts.get("mount-1").ServerID)
				}
				return
			}
			applied := mounts.get("mount-1").AppliedAt
			if setting == nil || !setting.Enabled || setting.ISOID != "iso-a" || setting.LastAppliedBy != serverdomain.BootMediaAppliedByEnrollment ||
				setting.LastAppliedAt == nil || !setting.LastAppliedAt.Equal(*applied) || setting.BootOverride != "Once" {
				t.Errorf("setting = %+v, want Boot Media enabled with the mount's ISO and outcome", setting)
			}
			if mounts.get("mount-1").ServerID != server.ID || mounts.outsideTx {
				t.Errorf("mount Server = %q (outside a transaction: %v), want %q in one", mounts.get("mount-1").ServerID, mounts.outsideTx, server.ID)
			}
		})
	}
}

// What a user chose stays, a disabled Boot Media included; the mount is still tied to the Server, so
// it stops holding its Boot ISO.
func TestBootISOMountAdoptionKeepsTheUsersSetting(t *testing.T) {
	for name, chosen := range map[string]serverdomain.BootMediaSetting{
		"disabled": {Enabled: false}, "another Boot ISO": {Enabled: true, ISOID: "iso-b", LastAppliedBy: serverdomain.BootMediaAppliedByPreflight},
	} {
		t.Run(name, func(t *testing.T) {
			server := newServer(func(s *serverdomain.Server) { setting := chosen; s.BootMedia = &setting })
			repo := &bootMediaRepo{servers: map[string]*serverdomain.Server{server.ID: server}}
			mounts := newFakeMounts(appliedMount("mount-1", nil))
			uc := NewBootISOMountAdoption(mounts, repo, repo, &addressEndpoints{}, &storetest.Transactor{})
			uc.now = func() time.Time { return mountNow.Add(15 * time.Minute) }
			if got, err := uc.Adopt(context.Background(), server.ID); err != nil || !got {
				t.Fatalf("Adopt = %v, %v; want a match", got, err)
			}
			if got := *repo.servers[server.ID].BootMedia; got != chosen {
				t.Errorf("setting = %+v, want the user's %+v", got, chosen)
			}
			if got := mounts.get("mount-1").ServerID; got != server.ID {
				t.Errorf("mount Server = %q, want %q", got, server.ID)
			}
		})
	}
}

// The pass gives each Server its own machine's mount, uses the one applied last when a machine was
// mounted twice, and goes on past a Server it cannot decide.
func TestBootISOMountAdoptAll(t *testing.T) {
	const otherUUID = "11111111-2222-3333-4444-555555555555"
	later := func(m *serverdomain.BootISOMount) {
		applied := mountNow.Add(9 * time.Minute)
		m.ISOID, m.StartedAt, m.AppliedAt = "iso-b", mountNow.Add(5*time.Minute), &applied
	}
	mounts := newFakeMounts(
		appliedMount("first", nil), appliedMount("second", later),
		appliedMount("other", func(m *serverdomain.BootISOMount) { m.HostUUID, m.BMCAddress = otherUUID, "10.0.0.6" }),
		appliedMount("waiting", func(m *serverdomain.BootISOMount) { m.HostUUID, m.BMCAddress = "", "10.0.0.7" }),
	)
	repo := &bootMediaRepo{servers: map[string]*serverdomain.Server{}}
	for id, uuid := range map[string]string{"srv-a": mountHostUUID, "srv-b": otherUUID, "srv-undecided": ""} {
		server := newServer(func(s *serverdomain.Server) { s.ID, s.Hardware.SystemUUID = id, uuid })
		repo.servers[id] = server
	}
	uc := NewBootISOMountAdoption(mounts, repo, repo, &addressEndpoints{err: serverdomain.ErrBMCConnectionUnavailable}, &storetest.Transactor{})
	uc.now = func() time.Time { return mountNow.Add(15 * time.Minute) }

	if adopted, err := uc.AdoptAll(context.Background()); err != nil || adopted != 2 {
		t.Fatalf("AdoptAll = %d, %v; want 2", adopted, err)
	}
	if got := repo.servers["srv-a"].BootMedia; got == nil || got.ISOID != "iso-b" {
		t.Errorf("srv-a setting = %+v, want the Boot ISO applied last", got)
	}
	for id, want := range map[string]string{"first": "srv-a", "second": "srv-a", "other": "srv-b", "waiting": ""} {
		if got := mounts.get(id).ServerID; got != want {
			t.Errorf("mount %s Server = %q, want %q", id, got, want)
		}
	}
	if adopted, err := uc.AdoptAll(context.Background()); err != nil || adopted != 0 {
		t.Errorf("second AdoptAll = %d, %v; want nothing left to do", adopted, err)
	}
}
