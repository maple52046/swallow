package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/core/store"
)

// BootISOMountAdoption recognizes the Servers that machines booted by a Boot ISO mount became, and
// enables their Boot Media with the same Boot ISO (decision 047).
//
// A Server comes only from reconciliation, which knows nothing of the mount. Without this, the Server
// would have Boot Media off while its BMC still holds the ISO, and its first inspection would restart
// it without the ISO being applied again. The matching rule is the contract's (boot-isos.md): the
// hardware UUID decides, and the BMC address only when a UUID is missing.
//
// It writes only a Server that never had a Boot Media setting, so it never overrides a user, and it
// never contacts a BMC. It runs from the inspection's ensure-boot-media Task and from a periodic
// pass, possibly at once: both writes are conditional and share a transaction, so the second finds
// nothing to do. It is safe for concurrent use.
type BootISOMountAdoption struct {
	mounts    serverdomain.BootISOMountStore
	servers   serverdomain.ServerRepository
	settings  serverdomain.BootMediaStore
	endpoints serverdomain.BootMediaEndpointSource
	tx        store.Transactor
	now       func() time.Time
}

// NewBootISOMountAdoption wires the use case; every dependency is required.
func NewBootISOMountAdoption(
	mounts serverdomain.BootISOMountStore,
	servers serverdomain.ServerRepository,
	settings serverdomain.BootMediaStore,
	endpoints serverdomain.BootMediaEndpointSource,
	tx store.Transactor,
) *BootISOMountAdoption {
	return &BootISOMountAdoption{
		mounts: mounts, servers: servers, settings: settings, endpoints: endpoints, tx: tx,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// Adopt recognizes one Server and reports whether it matched a mount. Errors: ErrServerNotFound,
// store errors, and ErrBMCConnectionUnavailable when only the BMC address can decide and the
// provisioner cannot be reached for it; the caller must retry rather than take that as no match.
func (uc *BootISOMountAdoption) Adopt(ctx context.Context, serverID string) (bool, error) {
	server, err := uc.servers.FindByID(ctx, serverID)
	if err != nil {
		return false, err
	}
	mounts, err := uc.unrecognized(ctx, server.Source.IntegrationID)
	if err != nil {
		return false, err
	}
	matched, err := uc.adopt(ctx, server, mounts)
	return len(matched) > 0, err
}

// AdoptAll recognizes every Server that appeared since a mount without one, and returns how many it
// matched. It reads no Server while no mount waits. One Server's failure is logged and does not stop
// the others; the next pass tries it again.
func (uc *BootISOMountAdoption) AdoptAll(ctx context.Context) (int, error) {
	mounts, err := uc.unrecognized(ctx, "")
	if err != nil {
		return 0, err
	}
	byIntegration := map[string][]*serverdomain.BootISOMount{}
	for _, mount := range mounts {
		byIntegration[mount.IntegrationID] = append(byIntegration[mount.IntegrationID], mount)
	}
	adopted := 0
	for integrationID, waiting := range byIntegration {
		result, err := uc.servers.List(ctx, serverdomain.ListFilter{IntegrationID: integrationID})
		if err != nil {
			return adopted, fmt.Errorf("list servers of integration %s: %w", integrationID, err)
		}
		for _, server := range result.Servers {
			matched, err := uc.adopt(ctx, server, waiting)
			if err != nil {
				if ctx.Err() != nil {
					return adopted, ctx.Err()
				}
				slog.Warn("recognize boot ISO mount", "serverId", server.ID, "server", server.DisplayName(), "error", err)
				continue
			}
			if len(matched) > 0 {
				adopted++
				waiting = withoutMounts(waiting, matched)
			}
		}
	}
	return adopted, nil
}

func (uc *BootISOMountAdoption) unrecognized(ctx context.Context, integrationID string) ([]*serverdomain.BootISOMount, error) {
	mounts, err := uc.mounts.ListUnrecognized(ctx, integrationID, uc.now().Add(-serverdomain.BootISOMountRetention))
	if err != nil {
		return nil, fmt.Errorf("list unrecognized boot ISO mounts: %w", err)
	}
	return mounts, nil
}

// adopt matches server against the mounts of its Integration, most recently applied first, and
// records the result. It returns the ids of the mounts that are this machine.
func (uc *BootISOMountAdoption) adopt(ctx context.Context, server *serverdomain.Server, mounts []*serverdomain.BootISOMount) ([]string, error) {
	matched, err := uc.match(ctx, server, mounts)
	if err != nil || len(matched) == 0 {
		return nil, err
	}
	latest := matched[0]
	setting := &serverdomain.BootMediaSetting{
		Enabled: true, ISOID: latest.ISOID, UpdatedAt: uc.now(),
		LastAppliedAt: latest.AppliedAt, LastAppliedBy: serverdomain.BootMediaAppliedByEnrollment, BootOverride: latest.BootOverride,
	}
	ids := make([]string, 0, len(matched))
	for _, mount := range matched {
		ids = append(ids, mount.ID)
	}
	var enabled bool
	err = uc.tx.InTransaction(ctx, func(ctx context.Context) error {
		var err error
		if enabled, err = uc.settings.SetBootMediaIfUnset(ctx, server.ID, setting); err != nil {
			return err
		}
		return uc.mounts.SetServer(ctx, ids, server.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("record the boot ISO mount of %s: %w", server.DisplayName(), err)
	}
	slog.Info("recognized a server booted from a boot ISO", "serverId", server.ID, "server", server.DisplayName(),
		"isoId", latest.ISOID, "mountIds", ids, "bootMediaEnabled", enabled)
	return ids, nil
}

// match returns the mounts that are server's machine, in the order given. It reads the BMC address,
// a provisioner call, only when a missing UUID leaves nothing else to decide by.
func (uc *BootISOMountAdoption) match(ctx context.Context, server *serverdomain.Server, mounts []*serverdomain.BootISOMount) ([]*serverdomain.BootISOMount, error) {
	if server.Absent {
		return nil, nil
	}
	var matched, undecided []*serverdomain.BootISOMount
	for _, mount := range mounts {
		// A Server known before the mount is not the machine the mount enrolled.
		if mount.IntegrationID != server.Source.IntegrationID || mount.AppliedAt == nil || server.CreatedAt.Before(mount.StartedAt) {
			continue
		}
		switch mount.MatchHost(server.Hardware.SystemUUID) {
		case serverdomain.BootISOMountMatches:
			matched = append(matched, mount)
		case serverdomain.BootISOMountNeedsBMC:
			undecided = append(undecided, mount)
		}
	}
	if len(matched) > 0 || len(undecided) == 0 {
		return matched, nil
	}
	endpoint, err := uc.endpoints.BootMediaEndpoint(ctx, server)
	switch {
	case errors.Is(err, serverdomain.ErrNoBMC), errors.Is(err, serverdomain.ErrBMCCredentialUnavailable):
		return nil, nil
	case err != nil:
		return nil, err
	case endpoint.BMC == nil:
		return nil, nil
	}
	for _, mount := range undecided {
		if mount.OnBMC(endpoint.BMC.Address) {
			matched = append(matched, mount)
		}
	}
	return matched, nil
}

// withoutMounts returns mounts without the ids.
func withoutMounts(mounts []*serverdomain.BootISOMount, ids []string) []*serverdomain.BootISOMount {
	taken := make(map[string]bool, len(ids))
	for _, id := range ids {
		taken[id] = true
	}
	rest := make([]*serverdomain.BootISOMount, 0, len(mounts))
	for _, mount := range mounts {
		if !taken[mount.ID] {
			rest = append(rest, mount)
		}
	}
	return rest
}
