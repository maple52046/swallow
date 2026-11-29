package server

import (
	"context"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/maple52046/swallow/internal/adapters/store/mongodb/mongotest"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
)

// Projections stored before decision 048 hold the MAAS word `commissioning`; they must read,
// and be filterable, as the generic `inspecting` until reconcile rewrites them.
func TestProvisioningStateLegacyCompatibility(t *testing.T) {
	reads := []struct {
		stored, want string
	}{
		{stored: "commissioning", want: "inspecting"},
		{stored: "inspecting", want: "inspecting"},
		{stored: "releasing", want: "releasing"},
		{stored: "", want: ""},
	}
	for _, tc := range reads {
		if got := provisioningStateFromStore(tc.stored); got != tc.want {
			t.Errorf("provisioningStateFromStore(%q) = %q, want %q", tc.stored, got, tc.want)
		}
	}

	filters := []struct {
		state string
		want  any
	}{
		{state: "inspecting", want: bson.M{"$in": []string{"inspecting", "commissioning"}}},
		{state: "releasing", want: "releasing"},
	}
	for _, tc := range filters {
		if got := provisioningStateQuery(tc.state); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("provisioningStateQuery(%q) = %#v, want %#v", tc.state, got, tc.want)
		}
	}
}

// The mirrored power control round-trips through the provisioning document, and a document
// stored before it existed reads as not observed rather than as a guessed control.
func TestProvisioningPowerControlRoundTrip(t *testing.T) {
	server := &serverdomain.Server{ID: "srv-1", Provisioning: &serverdomain.ProvisioningStatus{State: "deployed", PowerControl: "manual"}}
	if got := toServer(toDoc(server)).Provisioning.PowerControl; got != "manual" {
		t.Errorf("round trip PowerControl = %q, want %q", got, "manual")
	}
	legacy := &serverDoc{ID: "srv-2", Provisioning: &provisioningDoc{State: "deployed", PowerState: "on"}}
	if got := toServer(legacy).Provisioning.PowerControl; got != "" {
		t.Errorf("legacy PowerControl = %q, want empty", got)
	}
}

// The running Boot Media apply round-trips through its document, including a phase end.
func TestBootMediaApplyDocRoundTrip(t *testing.T) {
	ends := time.Date(2026, 10, 5, 1, 36, 25, 0, time.UTC)
	apply := &serverdomain.BootMediaApply{
		ISOID: "iso-1", Phase: serverdomain.BootMediaPhaseSettling,
		StartedAt:      time.Date(2026, 10, 5, 1, 32, 33, 0, time.UTC),
		PhaseStartedAt: time.Date(2026, 10, 5, 1, 33, 25, 0, time.UTC), PhaseEndsAt: &ends,
	}
	doc := newBootMediaApplyDoc(apply)
	got := toBootMediaApply(&doc)
	if got.ISOID != apply.ISOID || got.Phase != apply.Phase || !got.StartedAt.Equal(apply.StartedAt) ||
		!got.PhaseStartedAt.Equal(apply.PhaseStartedAt) || got.PhaseEndsAt == nil || !got.PhaseEndsAt.Equal(ends) {
		t.Errorf("round trip = %+v, want %+v", got, apply)
	}
}

// The stored BMC Profile reads back, and a probe stored before profiles existed names none.
func TestRedfishProfileRead(t *testing.T) {
	doc := &serverDoc{ID: "srv-1", Redfish: &redfishDoc{Support: "supported", Profile: "supermicro"}}
	if got := toServer(doc).Redfish.Profile; got != "supermicro" {
		t.Errorf("Profile = %q, want supermicro", got)
	}
	legacy := &serverDoc{ID: "srv-2", Redfish: &redfishDoc{Support: "supported"}}
	if got := toServer(legacy).Redfish.Profile; got != "" {
		t.Errorf("legacy Profile = %q, want empty", got)
	}
}

// GPU documents created before kind existed must become correctly classified as soon as the
// upgraded service reads them; waiting for a later inventory sweep would keep capacity wrong.
func TestGPUKindLegacyCompatibility(t *testing.T) {
	doc := &serverDoc{GPUs: []gpuDoc{
		{Vendor: "AMD", Model: "MI300X", Count: 8},
		{Vendor: "ASPEED Technology, Inc.", Model: "ASPEED Graphics Family", Count: 1},
	}}

	gpus := toServer(doc).Observed.GPUs
	if len(gpus) != 2 {
		t.Fatalf("toServer legacy GPUs length = %d, want 2", len(gpus))
	}
	if gpus[0].Kind != serverdomain.GPUKindCompute || gpus[1].Kind != serverdomain.GPUKindDisplay {
		t.Errorf("toServer legacy GPU kinds = [%q, %q], want [%q, %q]", gpus[0].Kind, gpus[1].Kind, serverdomain.GPUKindCompute, serverdomain.GPUKindDisplay)
	}

	docs := gpuDocs(gpus)
	if docs[0].Kind != "compute" || docs[1].Kind != "display" {
		t.Errorf("gpuDocs kinds = [%q, %q], want [compute, display]", docs[0].Kind, docs[1].Kind)
	}
}

// A member's conditions round-trip through the stored membership, and a membership stored before
// conditions existed reads with none.
func TestMembershipConditionsRoundTrip(t *testing.T) {
	_, db := mongotest.Database(t, "membership")
	repo, err := NewMongoServerRepo(db)
	if err != nil {
		t.Fatalf("NewMongoServerRepo() error = %v", err)
	}
	observedAt := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	insertServers(t, db,
		bson.M{"_id": "srv-1"},
		bson.M{"_id": "srv-2", "membership": bson.M{"platformId": "p1", "nodeName": "gpu-2", "role": "worker", "state": "ready", "observedAt": observedAt}},
	)
	since := time.Date(2026, 11, 30, 1, 2, 3, 0, time.UTC)
	membership := &serverdomain.MembershipStatus{PlatformID: "p1", NodeName: "gpu-1", Role: "worker", State: "ready", ObservedAt: observedAt,
		Conditions: []serverdomain.MembershipCondition{
			{Type: "AMDGPUUnhealthy", Status: "unknown"},
			{Type: "KernelDeadlock", Status: "false", Reason: "KernelHasNoDeadlock", Message: "kernel has no deadlock", LastTransitionTime: &since},
		}}
	if err := repo.SetMembership(context.Background(), "srv-1", membership); err != nil {
		t.Fatalf("SetMembership() error = %v", err)
	}

	got, err := repo.FindByID(context.Background(), "srv-1")
	if err != nil {
		t.Fatalf("FindByID(srv-1) error = %v", err)
	}
	if got.Membership == nil || !reflect.DeepEqual(got.Membership.Conditions, membership.Conditions) {
		t.Errorf("stored conditions = %+v, want %+v", got.Membership, membership.Conditions)
	}
	legacy, err := repo.FindByID(context.Background(), "srv-2")
	if err != nil {
		t.Fatalf("FindByID(srv-2) error = %v", err)
	}
	if legacy.Membership == nil || len(legacy.Membership.Conditions) != 0 {
		t.Errorf("legacy membership = %+v, want one without conditions", legacy.Membership)
	}
}
