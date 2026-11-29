package memory

import (
	"context"
	"fmt"
	"testing"

	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
)

func brokerTestServer(id, siteID, provisioningState string) *serverdomain.Server {
	return &serverdomain.Server{
		ID:           id,
		Source:       serverdomain.Source{SiteID: siteID, IntegrationID: "int", ProviderMachineID: "m-" + id},
		Provisioning: &serverdomain.ProvisioningStatus{State: provisioningState},
	}
}

func upsertEvent(server *serverdomain.Server) serverdomain.ServerEvent {
	return serverdomain.ServerEvent{
		Kind: serverdomain.ServerUpserted, ServerID: server.ID,
		SiteID: server.Source.SiteID, Server: server,
	}
}

// The broker must deliver a changed projection but suppress an identical re-publish, so the
// 30s reconcile pump does not flood clients with unchanged rows.
func TestServerEventBrokerFanoutAndDedup(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "")
	defer sub.Close()

	broker.PublishServerEvent(upsertEvent(brokerTestServer("a", "s1", "ready")))
	select {
	case event := <-sub.Events():
		if event.Kind != serverdomain.ServerUpserted || event.ServerID != "a" {
			t.Fatalf("first event = %#v, want upsert of a", event)
		}
	default:
		t.Fatal("expected the initial upsert to be delivered")
	}

	// Same UI-relevant projection: deduplicated.
	broker.PublishServerEvent(upsertEvent(brokerTestServer("a", "s1", "ready")))
	select {
	case event := <-sub.Events():
		t.Fatalf("expected an unchanged re-publish to be deduped, got %#v", event)
	default:
	}

	// Changed provisioning state: delivered.
	broker.PublishServerEvent(upsertEvent(brokerTestServer("a", "s1", "deploying")))
	select {
	case event := <-sub.Events():
		if event.Server == nil || event.Server.Provisioning.State != "deploying" {
			t.Fatalf("changed event = %#v, want provisioning state deploying", event)
		}
	default:
		t.Fatal("expected the changed projection to be delivered")
	}
}

// An OS Image rename changes only the mirrored deployed-image name, so the fingerprint must
// include it: otherwise the broker would treat the re-published projection as unchanged and the
// fleet list would not update live after a rename.
func TestServerEventBrokerDeliversDeployedImageNameChange(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "")
	defer sub.Close()

	first := brokerTestServer("a", "s1", "deployed")
	first.Provisioning.DeployedImageName = "Ubuntu 22.04 LTS"
	broker.PublishServerEvent(upsertEvent(first))
	select {
	case <-sub.Events():
	default:
		t.Fatal("expected the initial upsert to be delivered")
	}

	// Same projection except the swallow-owned display name: must still be delivered.
	renamed := brokerTestServer("a", "s1", "deployed")
	renamed.Provisioning.DeployedImageName = "Golden Ubuntu"
	broker.PublishServerEvent(upsertEvent(renamed))
	select {
	case event := <-sub.Events():
		if event.Server == nil || event.Server.Provisioning.DeployedImageName != "Golden Ubuntu" {
			t.Fatalf("changed event = %#v, want deployed image name Golden Ubuntu", event)
		}
	default:
		t.Fatal("expected a deployed-image-name-only change to be delivered, not deduped")
	}
}

// A member's conditions change without its state, so the fingerprint must include them for the
// fleet list and the Platform's members to show a new node problem live.
func TestServerEventBrokerDeliversMembershipConditionChange(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "")
	defer sub.Close()

	member := func(status string) *serverdomain.Server {
		server := brokerTestServer("a", "s1", "deployed")
		server.Membership = &serverdomain.MembershipStatus{PlatformID: "p1", NodeName: "a", Role: "worker", State: "ready",
			Conditions: []serverdomain.MembershipCondition{{Type: "KernelDeadlock", Status: status}}}
		return server
	}
	broker.PublishServerEvent(upsertEvent(member("false")))
	select {
	case <-sub.Events():
	default:
		t.Fatal("expected the initial upsert to be delivered")
	}

	broker.PublishServerEvent(upsertEvent(member("true")))
	select {
	case event := <-sub.Events():
		if event.Server == nil || event.Server.Membership.Conditions[0].Status != "true" {
			t.Fatalf("changed event = %#v, want the condition true", event)
		}
	default:
		t.Fatal("expected a condition-only change to be delivered, not deduped")
	}
}

// A Site-scoped subscriber must ignore another Site's upserts but still receive unscoped
// removals, which carry no Site.
func TestServerEventBrokerSiteScope(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "s1")
	defer sub.Close()

	broker.PublishServerEvent(upsertEvent(brokerTestServer("b", "s2", "ready")))
	select {
	case event := <-sub.Events():
		t.Fatalf("scoped subscriber received another Site's event: %#v", event)
	default:
	}

	broker.PublishServerEvent(serverdomain.ServerEvent{Kind: serverdomain.ServerRemoved, ServerID: "c"})
	select {
	case event := <-sub.Events():
		if event.Kind != serverdomain.ServerRemoved || event.ServerID != "c" {
			t.Fatalf("event = %#v, want removed of c", event)
		}
	default:
		t.Fatal("expected an unscoped removal to be delivered to a scoped subscriber")
	}
}

// A subscriber that never drains must be dropped (its channel closed) rather than blocking
// the publisher, so one stuck client cannot stall reconcile.
func TestServerEventBrokerDropsSlowSubscriber(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "")

	for i := 0; i < serverEventBufferSize+5; i++ {
		// Distinct removals never dedup, so the buffer fills and overflows.
		broker.PublishServerEvent(serverdomain.ServerEvent{
			Kind: serverdomain.ServerRemoved, ServerID: fmt.Sprintf("s-%d", i),
		})
	}

	closed := false
	for i := 0; i < serverEventBufferSize+10; i++ {
		if _, ok := <-sub.Events(); !ok {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("expected the overflowing subscriber to be dropped and its channel closed")
	}
}

// Close is idempotent, and publishing after Close neither panics nor delivers.
func TestServerEventBrokerCloseIsIdempotent(t *testing.T) {
	broker := NewServerEventBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := broker.Subscribe(ctx, "")
	sub.Close()
	sub.Close()

	broker.PublishServerEvent(upsertEvent(brokerTestServer("a", "s1", "ready")))
	if _, ok := <-sub.Events(); ok {
		t.Fatal("expected a closed subscription channel after Close")
	}
}

// ResetSubscribers closes every subscription, so each consumer reconnects and reloads, and forgets
// the fingerprints, so the next upsert of an unchanged Server is delivered again.
func TestServerEventBrokerResetSubscribers(t *testing.T) {
	broker := NewServerEventBroker()
	ctx := context.Background()
	server := &serverdomain.Server{ID: "srv-1", Source: serverdomain.Source{SiteID: "site-1"}}
	first := broker.Subscribe(ctx, "")
	broker.PublishServerEvent(serverdomain.ServerEvent{Kind: serverdomain.ServerUpserted, ServerID: "srv-1", SiteID: "site-1", Server: server})
	<-first.Events()

	broker.ResetSubscribers()
	if _, open := <-first.Events(); open {
		t.Fatal("subscription still open after reset")
	}
	first.Close()

	second := broker.Subscribe(ctx, "")
	defer second.Close()
	broker.PublishServerEvent(serverdomain.ServerEvent{Kind: serverdomain.ServerUpserted, ServerID: "srv-1", SiteID: "site-1", Server: server})
	select {
	case event := <-second.Events():
		if event.ServerID != "srv-1" {
			t.Errorf("event = %+v, want srv-1", event)
		}
	default:
		t.Error("an unchanged Server was suppressed after reset; want it delivered again")
	}
}
