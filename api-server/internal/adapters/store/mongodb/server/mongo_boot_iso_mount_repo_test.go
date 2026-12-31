package server

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	storemongo "github.com/maple52046/swallow/internal/adapters/store/mongodb"
	"github.com/maple52046/swallow/internal/adapters/store/mongodb/mongotest"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/core/store"
)

// mountStarted is recent, because the TTL monitor of a real server removes expired mounts.
func mountStarted() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func testMount(id, bmc string, change func(*serverdomain.BootISOMount)) *serverdomain.BootISOMount {
	started := mountStarted()
	mount := &serverdomain.BootISOMount{
		ID: id, ISOID: "iso-a", IntegrationID: "maas-1", BMCAddress: bmc, Status: serverdomain.BootISOMountRunning,
		Phase: serverdomain.BootMediaPhaseProbing, PhaseStartedAt: started, StartedAt: started, RequestedBy: "alice",
	}
	if change != nil {
		change(mount)
	}
	return mount
}

func TestBootISOMountDocRoundTrip(t *testing.T) {
	at := time.Date(2027, 1, 2, 2, 0, 0, 0, time.UTC)
	mount := &serverdomain.BootISOMount{
		ID: "m", ISOID: "iso-a", IntegrationID: "maas-1", BMCAddress: "10.0.0.5", Status: serverdomain.BootISOMountFailed,
		Phase: serverdomain.BootMediaPhaseRestarting, PhaseStartedAt: at, PhaseEndsAt: &at,
		Failure:   &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountRejected, Message: "refused"},
		StartedAt: at, AppliedAt: &at, FinishedAt: &at, RequestedBy: "alice", HostUUID: "u", BootOverride: "Once", ServerID: "srv",
	}
	doc := newBootISOMountDoc(mount)
	if got := toBootISOMount(&doc); !reflect.DeepEqual(got, mount) {
		t.Errorf("round trip = %+v, want %+v", got, mount)
	}
	if want := at.Add(serverdomain.BootISOMountRetention); !doc.ExpiresAt.Equal(want) {
		t.Errorf("expiresAt = %s, want %s", doc.ExpiresAt, want)
	}
}

func mountDatabase(t *testing.T) (store.Transactor, *MongoBootISOMountRepo, *MongoServerRepo, *mongo.Database) {
	t.Helper()
	client, db := mongotest.Database(t, "boot_iso_mount")
	mounts, err := NewMongoBootISOMountRepo(db)
	if err != nil {
		t.Fatalf("NewMongoBootISOMountRepo() error = %v", err)
	}
	servers, err := NewMongoServerRepo(db)
	if err != nil {
		t.Fatalf("NewMongoServerRepo() error = %v", err)
	}
	return storemongo.NewTransactor(client), mounts, servers, db
}

func create(t *testing.T, repo *MongoBootISOMountRepo, mounts ...*serverdomain.BootISOMount) {
	t.Helper()
	for _, mount := range mounts {
		if err := repo.Create(context.Background(), mount); err != nil {
			t.Fatalf("Create(%s) error = %v", mount.ID, err)
		}
	}
}

func mountIDs(mounts []*serverdomain.BootISOMount) string {
	ids := ""
	for _, mount := range mounts {
		ids += mount.ID + " "
	}
	return ids
}

// Of the mounts accepted at once for one BMC exactly one starts, and a finished one frees the BMC.
func TestBootISOMountOneRunningPerBMC(t *testing.T) {
	_, repo, _, _ := mountDatabase(t)
	ctx := context.Background()
	const attempts = 8
	errs := make([]error, attempts)
	var wait sync.WaitGroup
	for i := range attempts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			errs[i] = repo.Create(ctx, testMount(fmt.Sprintf("m-%d", i), "10.0.0.5", nil))
		}()
	}
	wait.Wait()
	started := -1
	for i, err := range errs {
		switch {
		case err == nil && started < 0:
			started = i
		case err == nil:
			t.Errorf("mounts %d and %d both started", started, i)
		case !errors.Is(err, serverdomain.ErrBootISOMountRunning):
			t.Errorf("Create(%d) error = %v, want ErrBootISOMountRunning", i, err)
		}
	}
	if started < 0 {
		t.Fatal("no mount started")
	}
	create(t, repo, testMount("other-bmc", "10.0.0.6", nil))
	finished := testMount(fmt.Sprintf("m-%d", started), "10.0.0.5", func(m *serverdomain.BootISOMount) { m.Status = serverdomain.BootISOMountSucceeded })
	if err := repo.Update(ctx, finished); err != nil {
		t.Fatalf("Update error = %v", err)
	}
	create(t, repo, testMount("again", "10.0.0.5", nil))
}

// A late write cannot revive a finished mount or drop its Server, and an abandoned one ends.
func TestBootISOMountUpdates(t *testing.T) {
	_, repo, _, _ := mountDatabase(t)
	ctx := context.Background()
	mount := testMount("m", "10.0.0.5", nil)
	abandoned := testMount("old", "10.0.0.6", func(m *serverdomain.BootISOMount) { m.StartedAt = m.StartedAt.Add(-time.Hour) })
	create(t, repo, mount, abandoned)

	applied := mountStarted()
	mount.Phase, mount.AppliedAt, mount.HostUUID, mount.PhaseEndsAt = serverdomain.BootMediaPhaseRestarting, &applied, "u", &applied
	if err := repo.Update(ctx, mount); err != nil {
		t.Fatalf("Update error = %v", err)
	}
	if err := repo.SetServer(ctx, []string{"m"}, "srv-1"); err != nil {
		t.Fatalf("SetServer error = %v", err)
	}
	mount.Status, mount.PhaseEndsAt = serverdomain.BootISOMountSucceeded, nil
	if err := repo.Update(ctx, mount); err != nil {
		t.Fatalf("Update error = %v", err)
	}
	mount.Status, mount.Phase = serverdomain.BootISOMountRunning, serverdomain.BootMediaPhaseProbing
	if err := repo.Update(ctx, mount); err != nil {
		t.Fatalf("late Update error = %v", err)
	}
	if err := repo.SetServer(ctx, []string{"m"}, "srv-2"); err != nil {
		t.Fatalf("second SetServer error = %v", err)
	}
	if err := repo.InterruptStale(ctx, mountStarted().Add(-serverdomain.BootISOMountStaleAfter)); err != nil {
		t.Fatalf("InterruptStale error = %v", err)
	}

	listed, err := repo.ListByISO(ctx, "iso-a", mountStarted().Add(-2*time.Hour))
	if err != nil || mountIDs(listed) != "m old " {
		t.Fatalf("ListByISO = %q, %v; want the newest first", mountIDs(listed), err)
	}
	if got := listed[0]; got.Status != serverdomain.BootISOMountSucceeded || got.Phase != serverdomain.BootMediaPhaseRestarting ||
		got.ServerID != "srv-1" || got.PhaseEndsAt != nil || got.AppliedAt == nil || got.HostUUID != "u" {
		t.Errorf("mount = %+v, want it finished with its first Server", got)
	}
	if got := listed[1]; got.Status != serverdomain.BootISOMountFailed || got.Failure == nil || got.Failure.Code != serverdomain.BootISOMountInterrupted || got.FinishedAt == nil {
		t.Errorf("abandoned mount = %+v (failure %+v), want interrupted", got, got.Failure)
	}
	if running, err := repo.CountRunning(ctx); err != nil || running != 0 {
		t.Errorf("CountRunning = %d, %v; want 0", running, err)
	}
}

// Only applied mounts without a Server wait to be recognized; those and the running ones hold the
// Boot ISO.
func TestBootISOMountWaitingAndHolding(t *testing.T) {
	_, repo, _, _ := mountDatabase(t)
	ctx := context.Background()
	now := mountStarted()
	appliedAt := func(at time.Time) func(*serverdomain.BootISOMount) {
		return func(m *serverdomain.BootISOMount) { m.Status, m.AppliedAt = serverdomain.BootISOMountFailed, &at }
	}
	create(t, repo,
		testMount("early", "10.0.0.1", appliedAt(now.Add(-2*time.Minute))),
		testMount("late", "10.0.0.2", appliedAt(now.Add(-time.Minute))),
		testMount("expired", "10.0.0.3", appliedAt(now.Add(-25*time.Hour))),
		testMount("never-applied", "10.0.0.4", func(m *serverdomain.BootISOMount) { m.Status = serverdomain.BootISOMountFailed }),
		testMount("recognized", "10.0.0.5", func(m *serverdomain.BootISOMount) { appliedAt(now)(m); m.ServerID = "srv" }),
		testMount("other", "10.0.0.6", func(m *serverdomain.BootISOMount) { appliedAt(now)(m); m.ISOID, m.IntegrationID = "iso-b", "maas-2" }),
		testMount("running", "10.0.0.7", nil),
	)
	since := now.Add(-serverdomain.BootISOMountRetention)
	for integration, want := range map[string]string{"maas-1": "late early ", "": "other late early "} {
		if got, err := repo.ListUnrecognized(ctx, integration, since); err != nil || mountIDs(got) != want {
			t.Errorf("ListUnrecognized(%q) = %q, %v; want %q", integration, mountIDs(got), err, want)
		}
	}
	if got, err := repo.CountHolding(ctx, "iso-a", now.Add(-serverdomain.BootISOMountStaleAfter), since); err != nil || got != 3 {
		t.Errorf("CountHolding(iso-a) = %d, %v; want early, late, and running", got, err)
	}
	if got, err := repo.CountHolding(ctx, "iso-c", now, since); err != nil || got != 0 {
		t.Errorf("CountHolding(iso-c) = %d, %v; want 0", got, err)
	}
}

// Boot Media is enabled only where it was never set, and together with the mount's Server or not at
// all.
func TestSetBootMediaIfUnset(t *testing.T) {
	tx, mounts, servers, db := mountDatabase(t)
	ctx := context.Background()
	insertServers(t, db, bson.M{"_id": "new"}, bson.M{"_id": "disabled", "bootMedia": bson.M{"enabled": false}}, bson.M{"_id": "rolled-back"})
	create(t, mounts, testMount("m", "10.0.0.5", func(m *serverdomain.BootISOMount) {
		at := mountStarted()
		m.Status, m.AppliedAt = serverdomain.BootISOMountSucceeded, &at
	}))
	setting := &serverdomain.BootMediaSetting{Enabled: true, ISOID: "iso-a", UpdatedAt: mountStarted(), LastAppliedBy: serverdomain.BootMediaAppliedByEnrollment}

	for id, want := range map[string]bool{"new": true, "disabled": false, "unknown": false} {
		if got, err := servers.SetBootMediaIfUnset(ctx, id, setting); err != nil || got != want {
			t.Errorf("SetBootMediaIfUnset(%s) = %v, %v; want %v", id, got, err, want)
		}
	}
	if got, err := servers.SetBootMediaIfUnset(ctx, "new", setting); err != nil || got {
		t.Errorf("second SetBootMediaIfUnset = %v, %v; want false", got, err)
	}
	if server, err := servers.FindByID(ctx, "new"); err != nil || server.BootMedia == nil || server.BootMedia.LastAppliedBy != serverdomain.BootMediaAppliedByEnrollment {
		t.Errorf("stored = %+v, %v; want Boot Media enabled by the enrollment", server, err)
	}
	if server, err := servers.FindByID(ctx, "disabled"); err != nil || server.BootMedia == nil || server.BootMedia.Enabled {
		t.Errorf("stored = %+v, %v; want the user's disabled setting", server, err)
	}

	aborted := errors.New("abort")
	err := tx.InTransaction(ctx, func(ctx context.Context) error {
		if _, err := servers.SetBootMediaIfUnset(ctx, "rolled-back", setting); err != nil {
			return err
		}
		if err := mounts.SetServer(ctx, []string{"m"}, "rolled-back"); err != nil {
			return err
		}
		return aborted
	})
	if !errors.Is(err, aborted) {
		t.Fatalf("InTransaction error = %v, want the abort", err)
	}
	if server, err := servers.FindByID(ctx, "rolled-back"); err != nil || server.BootMedia != nil {
		t.Errorf("stored = %+v, %v; want nothing after a rollback", server, err)
	}
	if waiting, err := mounts.ListUnrecognized(ctx, "", mountStarted().Add(-time.Hour)); err != nil || mountIDs(waiting) != "m " {
		t.Errorf("ListUnrecognized = %q, %v; want the mount still waiting after a rollback", mountIDs(waiting), err)
	}
}
