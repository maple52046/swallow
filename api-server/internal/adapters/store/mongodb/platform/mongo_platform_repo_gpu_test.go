package platform

import (
	"context"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/mongo"

	"github.com/maple52046/swallow/internal/adapters/store/mongodb/mongotest"
	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// platformTestDatabase returns a throwaway database on SWALLOW_TEST_MONGO_URI, dropped when the
// test ends. The test skips without the variable so `go test ./...` stays green without Mongo.
func platformTestDatabase(t *testing.T) *mongo.Database {
	t.Helper()
	_, db := mongotest.Database(t, "platform")
	return db
}

func TestGPUOperatorRecordIsFencedOnItsWorkflow(t *testing.T) {
	ctx := context.Background()
	repo, err := NewMongoPlatformRepo(platformTestDatabase(t), nil)
	if err != nil {
		t.Fatalf("NewMongoPlatformRepo: %v", err)
	}
	platform := &platformdomain.Platform{
		ID: "p1", SiteID: "site-1", Name: "lab-k0s", Type: platformdomain.PlatformTypeKubernetes,
		GPUStackOwner: platformdomain.GPUStackOwnerProvisioning, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := repo.Create(ctx, platform); err != nil {
		t.Fatalf("Create: %v", err)
	}
	record := &platformdomain.GPUOperator{
		Settings: platformdomain.GPUOperatorSettings{
			Enabled: true, Version: "v1.5.1", AllocationMode: platformdomain.GPUAllocationDRA,
			DRADriverVersion: "v1.0.1", ResourceNaming: platformdomain.GPUResourceNamingSingle,
			NodeLabeller: true,
		},
		State: platformdomain.GPUOperatorInstalling, LastWorkflowID: "wf-2", UpdatedAt: time.Now().UTC(),
	}
	if err := repo.SetGPUOperator(ctx, "p1", record, platformdomain.GPUStackOwnerGPUOperator); err != nil {
		t.Fatalf("SetGPUOperator: %v", err)
	}

	if updated, err := repo.UpdateGPUOperatorState(ctx, "p1", "wf-1", platformdomain.GPUOperatorFailed, time.Now().UTC()); err != nil || updated {
		t.Errorf("UpdateGPUOperatorState(superseded wf-1) = %v, %v; want false, nil", updated, err)
	}
	if updated, err := repo.UpdateGPUOperatorState(ctx, "p1", "wf-2", platformdomain.GPUOperatorReady, time.Now().UTC()); err != nil || !updated {
		t.Errorf("UpdateGPUOperatorState(wf-2) = %v, %v; want true, nil", updated, err)
	}
	read, err := repo.FindByID(ctx, "p1")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	got := read.GPUOperator
	if got == nil || got.State != platformdomain.GPUOperatorReady || got.Settings.DRADriverVersion != "v1.0.1" ||
		read.GPUStackOwner != platformdomain.GPUStackOwnerGPUOperator {
		t.Fatalf("FindByID GPU Operator = %+v, owner %s; want ready DRA v1.0.1 under gpu-operator", got, read.GPUStackOwner)
	}

	if _, err := repo.UpdateGPUOperatorState(ctx, "p1", "wf-2", platformdomain.GPUOperatorAbsent, time.Now().UTC()); err != nil {
		t.Fatalf("UpdateGPUOperatorState(absent): %v", err)
	}
	if read, _ = repo.FindByID(ctx, "p1"); read.GPUStackOwner != platformdomain.GPUStackOwnerProvisioning {
		t.Errorf("owner after absent = %s, want provisioning", read.GPUStackOwner)
	}

	if err := repo.SetGPUOperator(ctx, "p1", nil, platformdomain.GPUStackOwnerProvisioning); err != nil {
		t.Fatalf("SetGPUOperator(nil): %v", err)
	}
	if read, _ = repo.FindByID(ctx, "p1"); read.GPUOperator != nil {
		t.Errorf("GPU Operator after nil write = %+v, want removed", read.GPUOperator)
	}
	if err := repo.SetGPUOperator(ctx, "missing", record, platformdomain.GPUStackOwnerGPUOperator); err != platformdomain.ErrPlatformNotFound {
		t.Errorf("SetGPUOperator(missing) error = %v, want ErrPlatformNotFound", err)
	}
}

// A run's Auto Node Remediation outcome is written only under the record's fence, survives a
// rewrite of the record that carries it, and reads back with an empty Server list rather than none.
func TestRemediationOutcomeIsFencedAndRoundTrips(t *testing.T) {
	ctx := context.Background()
	repo, err := NewMongoPlatformRepo(platformTestDatabase(t), nil)
	if err != nil {
		t.Fatalf("NewMongoPlatformRepo: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := repo.Create(ctx, &platformdomain.Platform{
		ID: "p1", SiteID: "site-1", Name: "lab-k0s", Type: platformdomain.PlatformTypeKubernetes,
		GPUStackOwner: platformdomain.GPUStackOwnerProvisioning, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	record := &platformdomain.GPUOperator{
		Settings: platformdomain.GPUOperatorSettings{Enabled: true, Version: "v1.5.1"},
		State:    platformdomain.GPUOperatorInstalling, LastWorkflowID: "wf-2", UpdatedAt: now,
	}
	if err := repo.SetGPUOperator(ctx, "p1", record, platformdomain.GPUStackOwnerGPUOperator); err != nil {
		t.Fatalf("SetGPUOperator: %v", err)
	}
	if read, _ := repo.FindByID(ctx, "p1"); read.GPUOperator.RemediationOutcome != nil {
		t.Fatalf("outcome before any report = %+v, want none", read.GPUOperator.RemediationOutcome)
	}

	vf := platformdomain.AutoNodeRemediationOutcome{VirtualFunctionServerIDs: []string{"s1", "s2"}, ReportedAt: now}
	if recorded, err := repo.RecordRemediationOutcome(ctx, "p1", "wf-1", vf); err != nil || recorded {
		t.Errorf("RecordRemediationOutcome(superseded wf-1) = %v, %v; want false, nil", recorded, err)
	}
	if recorded, err := repo.RecordRemediationOutcome(ctx, "p1", "wf-2", vf); err != nil || !recorded {
		t.Fatalf("RecordRemediationOutcome(wf-2) = %v, %v; want true, nil", recorded, err)
	}
	read, err := repo.FindByID(ctx, "p1")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got := read.GPUOperator.RemediationOutcome; got == nil || got.Active || !reflect.DeepEqual(got.VirtualFunctionServerIDs, vf.VirtualFunctionServerIDs) ||
		!got.ReportedAt.Equal(now) {
		t.Fatalf("outcome = %+v, want %+v", got, vf)
	}

	rewritten := *read.GPUOperator
	rewritten.LastWorkflowID, rewritten.State = "wf-3", platformdomain.GPUOperatorInstalling
	if err := repo.SetGPUOperator(ctx, "p1", &rewritten, platformdomain.GPUStackOwnerGPUOperator); err != nil {
		t.Fatalf("SetGPUOperator(rewrite): %v", err)
	}
	if recorded, err := repo.RecordRemediationOutcome(ctx, "p1", "wf-3", platformdomain.AutoNodeRemediationOutcome{Active: true, ReportedAt: now}); err != nil || !recorded {
		t.Fatalf("RecordRemediationOutcome(wf-3) = %v, %v; want true, nil", recorded, err)
	}
	read, _ = repo.FindByID(ctx, "p1")
	if got := read.GPUOperator.RemediationOutcome; got == nil || !got.Active || got.VirtualFunctionServerIDs == nil || len(got.VirtualFunctionServerIDs) != 0 {
		t.Errorf("outcome = %+v, want active with an empty Server list", got)
	}
	if recorded, err := repo.RecordRemediationOutcome(ctx, "missing", "wf-3", vf); err != nil || recorded {
		t.Errorf("RecordRemediationOutcome(missing) = %v, %v; want false, nil", recorded, err)
	}
}
