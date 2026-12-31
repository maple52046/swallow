package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/shared/wire"
)

const (
	// bootISOMountTimeout bounds one mount: a mount and its three-minute settle, which a BMC that
	// drops the ISO makes swallow repeat once, then the boot direction, the restart, and its check.
	// It must stay below serverdomain.BootISOMountStaleAfter, after which a running record is taken
	// as abandoned.
	bootISOMountTimeout = 9 * time.Minute
	// bootISOMountWriteTimeout bounds one write of a mount's progress or outcome.
	bootISOMountWriteTimeout = 5 * time.Second
)

// errBootISOMountsClosed means the API process is stopping, so a mount would only be interrupted.
var errBootISOMountsClosed = errors.New("the API service is stopping")

// BootISOMountUseCase boots machines that are not Servers yet from a Boot ISO through their BMC
// (decision 047), with the BMC account each request carries.
//
// A mount outlives its request, so it runs on a goroutine this use case owns: started by Start,
// bounded by bootISOMountTimeout, and stopped by Close. The account exists only in that goroutine.
// It is never passed to the store or a log, which is also why a mount is not a Workflow and is not
// resumed after the process stops. Everything a client sees comes from the stored record, so any API
// process can report a mount another one runs.
//
// It drives the BMC only through BMCBootController, the part of Boot Media's port it needs, and changes nothing until it
// knows that the BMC can do it, that the machine is not a present Server, and that the machine is
// off or may be restarted. Authorization (admin) is the delivery layer's job. It is safe for
// concurrent use.
type BootISOMountUseCase struct {
	mounts  serverdomain.BootISOMountStore
	servers serverdomain.ServerRepository
	bmc     serverdomain.BMCBootController
	isos    serverdomain.BootISOResolver
	now     func() time.Time
	newID   func() string
	// timeout and resetCheck override the mount's limit and the wait after the restart in tests.
	timeout    time.Duration
	resetCheck time.Duration

	// mu guards closed; done is closed with it and stops every running mount. running counts the
	// mount goroutines and is only added to under mu while not closed, so Close never misses one.
	mu      sync.Mutex
	closed  bool
	done    chan struct{}
	running sync.WaitGroup
}

// NewBootISOMountUseCase wires the use case. The caller must Close it when the process stops, before
// the store is disconnected.
func NewBootISOMountUseCase(
	mounts serverdomain.BootISOMountStore,
	servers serverdomain.ServerRepository,
	bmc serverdomain.BMCBootController,
	isos serverdomain.BootISOResolver,
) *BootISOMountUseCase {
	return &BootISOMountUseCase{
		mounts: mounts, servers: servers, bmc: bmc, isos: isos,
		now: func() time.Time { return time.Now().UTC() }, newID: uuid.NewString,
		timeout: bootISOMountTimeout, resetCheck: bootMediaResetCheck, done: make(chan struct{}),
	}
}

// StartBootISOMountInput is one request to mount a Boot ISO on one BMC. Password must not be logged
// or stored by anything that handles this value.
type StartBootISOMountInput struct {
	ISOID      string
	BMCAddress string
	Username   string
	Password   string
	// RestartRunning agrees to restart a machine that is not off.
	RestartRunning bool
	// RequestedBy is the authenticated user's username.
	RequestedBy string
}

// Start accepts a mount and returns it running; it continues after Start returns. A refusal creates
// no record. Errors: ErrInvalidBootISOMount, ErrBootISOUnknown, ErrBootMediaNotConfigured (the Boot
// ISO is not served), ErrBootISOMountServerExists, ErrTooManyBootISOMounts, ErrBootISOMountRunning.
func (uc *BootISOMountUseCase) Start(ctx context.Context, input StartBootISOMountInput) (*serverdomain.BootISOMount, error) {
	address, err := serverdomain.NormalizeBMCAddress(input.BMCAddress)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(input.Username)
	if username == "" || input.Password == "" {
		return nil, fmt.Errorf("%w: the BMC username and password are required", serverdomain.ErrInvalidBootISOMount)
	}
	image, err := uc.isos.Resolve(ctx, input.ISOID)
	if err != nil {
		return nil, err
	}
	existing, err := uc.presentServer(ctx, func(server *serverdomain.Server) bool {
		return server.OnBMC(address)
	})
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("%w (%s); use the Boot Media of that Server", serverdomain.ErrBootISOMountServerExists, existing.DisplayName())
	}
	// The store keeps milliseconds; the times compared later must survive a round trip.
	started := uc.now().Truncate(time.Millisecond)
	if err := uc.mounts.InterruptStale(ctx, started.Add(-serverdomain.BootISOMountStaleAfter)); err != nil {
		return nil, fmt.Errorf("end abandoned boot ISO mounts: %w", err)
	}
	// Counting and creating are two steps, so requests that arrive together can exceed the bound by
	// a few. It protects the process, not an invariant.
	count, err := uc.mounts.CountRunning(ctx)
	if err != nil {
		return nil, fmt.Errorf("count boot ISO mounts: %w", err)
	}
	if count >= serverdomain.MaxRunningBootISOMounts {
		return nil, serverdomain.ErrTooManyBootISOMounts
	}

	uc.mu.Lock()
	if uc.closed {
		uc.mu.Unlock()
		return nil, errBootISOMountsClosed
	}
	uc.running.Add(1)
	uc.mu.Unlock()

	mount := serverdomain.BootISOMount{
		ID: uc.newID(), ISOID: image.ID, IntegrationID: image.IntegrationID, BMCAddress: address,
		Status: serverdomain.BootISOMountRunning, Phase: serverdomain.BootMediaPhaseProbing,
		PhaseStartedAt: started, StartedAt: started, RequestedBy: input.RequestedBy,
	}
	if err := uc.mounts.Create(ctx, &mount); err != nil {
		uc.running.Done()
		return nil, err
	}
	endpoint := serverdomain.BMCEndpoint{Address: address, Username: username, Password: input.Password}
	go uc.run(mount, endpoint, image.URL, input.RestartRunning)
	return &mount, nil
}

// List returns the mounts of a Boot ISO within the retention, newest first, as they read now.
// Errors: ErrBootISOUnknown.
func (uc *BootISOMountUseCase) List(ctx context.Context, isoID string) ([]serverdomain.BootISOMount, error) {
	// A Boot ISO that is not served any more still has mounts to report.
	if _, err := uc.isos.Resolve(ctx, isoID); err != nil && !errors.Is(err, serverdomain.ErrBootMediaNotConfigured) {
		return nil, err
	}
	now := uc.now()
	stored, err := uc.mounts.ListByISO(ctx, isoID, now.Add(-serverdomain.BootISOMountRetention))
	if err != nil {
		return nil, fmt.Errorf("list boot ISO mounts: %w", err)
	}
	mounts := make([]serverdomain.BootISOMount, 0, len(stored))
	for _, mount := range stored {
		mounts = append(mounts, mount.Observed(now))
	}
	return mounts, nil
}

// Close stops every running mount, which records itself as interrupted, and waits for them until ctx
// ends. Later Starts are refused. It may be called more than once.
func (uc *BootISOMountUseCase) Close(ctx context.Context) error {
	uc.mu.Lock()
	if !uc.closed {
		uc.closed = true
		close(uc.done)
	}
	uc.mu.Unlock()
	finished := make(chan struct{})
	go func() {
		uc.running.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// run performs an accepted mount and records its outcome. It is the mount's goroutine: it ends at
// the outcome, the timeout, or Close, and drops the account with it.
func (uc *BootISOMountUseCase) run(mount serverdomain.BootISOMount, endpoint serverdomain.BMCEndpoint, isoURL string, restartRunning bool) {
	defer uc.running.Done()
	// The request that started the mount has ended, so this is the root of its own context.
	ctx, cancel := context.WithTimeout(context.Background(), uc.timeout)
	defer cancel()
	go func() {
		select {
		case <-uc.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	failure := uc.boot(ctx, &mount, endpoint, isoURL, restartRunning)
	finished := uc.now().Truncate(time.Millisecond)
	mount.Status, mount.FinishedAt, mount.PhaseEndsAt = serverdomain.BootISOMountSucceeded, &finished, nil
	if failure != nil {
		mount.Status, mount.Failure = serverdomain.BootISOMountFailed, failure
		// A stopped or timed-out mount fails with whatever call it was in; say what really ended it.
		switch {
		case uc.isClosed():
			mount.Failure = serverdomain.InterruptedBootISOMount()
		case ctx.Err() != nil:
			mount.Failure = &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountBMCUnreachable,
				Message: fmt.Sprintf("The BMC at %s did not finish within %d minutes.", mount.BMCAddress, int(uc.timeout.Minutes()))}
		}
		slog.Warn("boot ISO mount failed", "mountId", mount.ID, "isoId", mount.ISOID, "bmc", mount.BMCAddress,
			"phase", mount.Phase, "code", mount.Failure.Code, "reason", mount.Failure.Message)
	}
	uc.record(&mount)
}

func (uc *BootISOMountUseCase) isClosed() bool {
	select {
	case <-uc.done:
		return true
	default:
		return false
	}
}

// boot takes the machine from an unknown BMC to a boot from isoURL, keeping mount's progress
// recorded. Every check comes before the first change to the BMC.
func (uc *BootISOMountUseCase) boot(ctx context.Context, mount *serverdomain.BootISOMount, endpoint serverdomain.BMCEndpoint, isoURL string, restartRunning bool) *serverdomain.BootISOMountFailure {
	host, err := uc.bmc.ReadHost(ctx, endpoint)
	if err != nil {
		return uc.failure(mount, err)
	}
	mount.HostUUID = host.UUID
	existing, err := uc.presentServer(ctx, func(server *serverdomain.Server) bool {
		return serverdomain.SharesHostUUID(server.Hardware.SystemUUID, host.UUID)
	})
	switch {
	case err != nil:
		return uc.failure(mount, err)
	case existing != nil:
		return &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountServerExists,
			Message: fmt.Sprintf("This machine is already the Server %s. Use its Boot Media.", existing.DisplayName())}
	case !host.PoweredOff && !restartRunning:
		return &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountHostRunning,
			Message: "The machine is not powered off. Power it off, or agree to restart it."}
	}

	enter := func(phase serverdomain.BootMediaPhase, endsAt *time.Time) {
		mount.Phase, mount.PhaseStartedAt, mount.PhaseEndsAt = phase, uc.now().Truncate(time.Millisecond), endsAt
		uc.record(mount)
	}
	mode, _, err := uc.bmc.ApplyBootMedia(serverdomain.WithBootMediaPhaseReporter(ctx, enter), endpoint, isoURL)
	if err != nil {
		return uc.failure(mount, err)
	}
	applied := uc.now().Truncate(time.Millisecond)
	mount.AppliedAt, mount.BootOverride = &applied, mode

	enter(serverdomain.BootMediaPhaseRestarting, nil)
	if err := uc.bmc.ResetHost(ctx, endpoint); err != nil {
		return uc.failure(mount, err)
	}
	// Some BMCs drop a fresh mount at a power-on, long before the BIOS looks for boot devices.
	if err := sleepContext(ctx, uc.resetCheck); err != nil {
		return uc.failure(mount, err)
	}
	state, err := uc.bmc.ReadBootMedia(ctx, endpoint, isoURL)
	if err != nil {
		return uc.failure(mount, err)
	}
	if !state.MediaInserted {
		if _, err := uc.bmc.MountBootMedia(ctx, endpoint, isoURL); err != nil {
			return uc.failure(mount, err)
		}
	}
	return nil
}

// presentServer returns a present Server that matches, or nil. A Server the provisioner no longer
// reports does not count: its machine may be enrolled again.
func (uc *BootISOMountUseCase) presentServer(ctx context.Context, matches func(*serverdomain.Server) bool) (*serverdomain.Server, error) {
	result, err := uc.servers.List(ctx, serverdomain.ListFilter{})
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	for _, server := range result.Servers {
		if !server.Absent && matches(server) {
			return server, nil
		}
	}
	return nil, nil
}

// record writes the mount's progress or outcome. A failed write is only logged: progress must not
// fail the mount it describes, and an outcome that is lost reads as interrupted once it is stale.
// The write is detached from the mount's own deadline, which may be what ended it.
func (uc *BootISOMountUseCase) record(mount *serverdomain.BootISOMount) {
	ctx, cancel := context.WithTimeout(context.Background(), bootISOMountWriteTimeout)
	defer cancel()
	current := *mount
	if err := uc.mounts.Update(ctx, &current); err != nil {
		slog.Warn("record boot ISO mount", "mountId", mount.ID, "phase", mount.Phase, "status", mount.Status, "error", err)
	}
}

// failure classifies a controller or store error. The controller never puts the account into an
// error, so its explanation can be shown and logged as it is.
func (uc *BootISOMountUseCase) failure(mount *serverdomain.BootISOMount, err error) *serverdomain.BootISOMountFailure {
	detail := ""
	var d detailed
	if errors.As(err, &d) {
		detail = d.Detail()
	}
	switch {
	case errors.Is(err, serverdomain.ErrBMCUnreachable), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return bmcFailure(serverdomain.BootISOMountBMCUnreachable, mount.BMCAddress, detail)
	case errors.Is(err, serverdomain.ErrBootMediaUnsupported):
		return bmcFailure(serverdomain.BootISOMountUnsupported, mount.BMCAddress, detail)
	case errors.Is(err, serverdomain.ErrBootMediaRejected):
		return bmcFailure(serverdomain.BootISOMountRejected, mount.BMCAddress, detail)
	}
	slog.Error("boot ISO mount", "mountId", mount.ID, "phase", mount.Phase, "error", err)
	return &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountInternal, Message: "Swallow could not complete the mount."}
}

// bmcFailure is a failure the BMC caused, in user terms, followed by its own explanation.
func bmcFailure(code serverdomain.BootISOMountFailureCode, address, detail string) *serverdomain.BootISOMountFailure {
	message := map[serverdomain.BootISOMountFailureCode]string{
		serverdomain.BootISOMountBMCUnreachable: "The BMC at %s could not be reached.",
		serverdomain.BootISOMountUnsupported:    "The BMC at %s cannot boot the machine from a Boot ISO.",
		serverdomain.BootISOMountRejected:       "The BMC at %s refused the request.",
	}[code]
	message = fmt.Sprintf(message, address)
	if detail = strings.TrimSpace(detail); detail != "" {
		message += " " + detail
	}
	return &serverdomain.BootISOMountFailure{Code: code, Message: message}
}

// BootISOMountItem is the published shape of a Boot ISO mount (contract boot-isos.md). The host UUID
// and boot override are left out: they only serve recognizing the Server.
type BootISOMountItem struct {
	ID             string                 `json:"id"`
	ISOID          string                 `json:"isoId"`
	BMCAddress     string                 `json:"bmcAddress"`
	Status         string                 `json:"status"`
	Phase          string                 `json:"phase"`
	PhaseStartedAt string                 `json:"phaseStartedAt"`
	PhaseEndsAt    *string                `json:"phaseEndsAt"`
	Error          *BootISOMountErrorItem `json:"error"`
	StartedAt      string                 `json:"startedAt"`
	AppliedAt      *string                `json:"appliedAt"`
	FinishedAt     *string                `json:"finishedAt"`
	RequestedBy    string                 `json:"requestedBy,omitempty"`
	ServerID       *string                `json:"serverId"`
}

// BootISOMountErrorItem is why a mount failed; clients branch only on Code.
type BootISOMountErrorItem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ToBootISOMountItem maps a mount onto its published shape.
func ToBootISOMountItem(mount serverdomain.BootISOMount) BootISOMountItem {
	item := BootISOMountItem{
		ID: mount.ID, ISOID: mount.ISOID, BMCAddress: mount.BMCAddress, Status: string(mount.Status),
		Phase: string(mount.Phase), PhaseStartedAt: wire.Time(mount.PhaseStartedAt), PhaseEndsAt: wire.OptionalTime(mount.PhaseEndsAt),
		StartedAt: wire.Time(mount.StartedAt), AppliedAt: wire.OptionalTime(mount.AppliedAt), FinishedAt: wire.OptionalTime(mount.FinishedAt),
		RequestedBy: mount.RequestedBy, ServerID: wire.String(mount.ServerID),
	}
	if mount.Failure != nil {
		item.Error = &BootISOMountErrorItem{Code: string(mount.Failure.Code), Message: mount.Failure.Message}
	}
	return item
}
