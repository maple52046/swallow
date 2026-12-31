package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/maple52046/swallow/internal/adapters/executor/temporalworkflow"
	serverapp "github.com/maple52046/swallow/internal/core/server/application"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
)

// ensureBootMediaTaskKind is the internal Task that re-applies a Server's Boot Media before its
// provision-os Task (decision 047). The kind is part of the published Workflow vocabulary
// (contract provisioning.md); renaming it breaks Workflows already persisted.
const ensureBootMediaTaskKind = "ensure-boot-media"

// bootMediaISOParameter is the provision-os Task parameter holding the Boot Media ISO URL frozen
// for the Workflow; it is present only for a Server with Boot Media enabled at acceptance.
const bootMediaISOParameter = "bootMediaIsoUrl"

// The provision-os observer of a Boot Media Server watches its deployment boot (decision 047),
// timed from its first Deploying reading: the provisioner powers the host on as it enters
// Deploying.
//
// bootMediaMediaCheck is when it checks, once, that the BMC still holds the ISO, mounting it again
// if not: AMI can drop a fresh mount at that power-on, and two minutes in is early in a server's
// POST (four to nine minutes to the network boot on the reference GPU server).
//
// bootMediaBootCheck is when, if the provisioner has recorded nothing since the deployment start
// (the host never network-booted into it), it re-applies Boot Media and restarts the host. It
// must exceed the slowest POST observed, and leave room before the stage-stall window for the
// restarted boot to reach the provisioner.
const (
	bootMediaMediaCheck = 2 * time.Minute
	bootMediaBootCheck  = 10 * time.Minute
)

// bootMediaEnsurer is the slice of the Boot Media use case the internal executor needs.
type bootMediaEnsurer interface {
	Ensure(ctx context.Context, serverID string, iso serverapp.BootISORef) (serverapp.EnsureOutcome, error)
}

// The ensure-boot-media Task parameters frozen at acceptance: the Boot ISO's id (which libvirt Boot
// Media uploads, decision 055) and its URL (which a BMC mounts). A Workflow persisted before
// libvirt Boot Media carries only the URL.
const (
	ensureISOIDParameter  = "isoId"
	ensureISOURLParameter = "isoUrl"
)

// bootISOMountRecognizer is the slice of the Boot ISO mount adoption the internal executor needs.
type bootISOMountRecognizer interface {
	Adopt(ctx context.Context, serverID string) (bool, error)
}

// bootMediaBootRecoverer is the slice of the Boot Media use case the provision-os observer uses
// to recover a deployment boot that missed the ISO.
type bootMediaBootRecoverer interface {
	RecoverDeploymentBoot(ctx context.Context, serverID, isoURL string, notBooted bool) (bool, error)
}

// bootMediaWatch is one provision-os observation's Boot Media boot watch: a media check, then a
// boot check — the only one that restarts the host. It is inert for a Task without a frozen ISO
// URL or an executor without a recoverer.
type bootMediaWatch struct {
	recoverer              bootMediaBootRecoverer
	isoURL                 string
	mediaCheck, bootCheck  time.Duration
	since                  time.Time
	mediaChecked, finished bool
}

func (e providerStepExecutor) newBootMediaWatch(step temporalworkflow.StepExecutionInput) *bootMediaWatch {
	isoURL, _ := step.Step.Parameters[bootMediaISOParameter].(string)
	w := &bootMediaWatch{recoverer: e.bootMedia, isoURL: isoURL, mediaCheck: bootMediaMediaCheck, bootCheck: bootMediaBootCheck}
	if e.bootMediaMediaWait > 0 {
		w.mediaCheck = e.bootMediaMediaWait
	}
	if e.bootMediaBootWait > 0 {
		w.bootCheck = e.bootMediaBootWait
	}
	w.finished = e.bootMedia == nil || isoURL == ""
	return w
}

// observe runs the due check of a Deploying reading against the deployment's progress and
// reports whether it restarted the host. The first reading starts the clock, not the attempt's
// start, which precedes the ensure Task's mount and settle. The boot check needs the provider's
// event stream: without a recorded deployment-start event it cannot tell a host that never booted
// from a provider that reports nothing, so it does nothing. A failed check is logged, not
// surfaced: the deployment may still boot the ISO, and the observer's stage-stall detection
// reports one that never does.
func (w *bootMediaWatch) observe(ctx context.Context, serverID string, progress deploymentProgress, now time.Time) bool {
	if w.finished {
		return false
	}
	if w.since.IsZero() {
		w.since = now
	}
	elapsed := now.Sub(w.since)
	switch {
	case !w.mediaChecked && elapsed >= w.mediaCheck:
		w.mediaChecked = true
		w.recover(ctx, serverID, false, "boot media mounted again during the deployment boot")
	case w.mediaChecked && elapsed >= w.bootCheck:
		w.finished = true
		if awaitingNetworkBoot(progress) {
			return w.recover(ctx, serverID, true, "boot media re-applied and host restarted for the deployment boot")
		}
	}
	return false
}

func (w *bootMediaWatch) recover(ctx context.Context, serverID string, notBooted bool, done string) bool {
	changed, err := w.recoverer.RecoverDeploymentBoot(ctx, serverID, w.isoURL, notBooted)
	switch {
	case err != nil:
		slog.Warn("boot media deployment boot recovery failed", "serverId", serverID, "notBooted", notBooted, "error", err)
	case changed:
		slog.Info(done, "serverId", serverID)
	}
	return changed
}

// awaitingNetworkBoot reports whether the provider's newest event of this attempt is still the
// deployment start — for MAAS the "Deploying" event, followed by "Performing PXE boot" once the
// host network-boots into the deployment.
func awaitingNetworkBoot(progress deploymentProgress) bool {
	return progress.shown.eventType != "" && providerEventStage(progress.shown.eventType) == "deploying"
}

// ensureBootMedia runs one ensure-boot-media Task. A BMC failure is retryable: the BMC may be
// busy or briefly unreachable, and the user can retry the Task once it answers; the dependent
// provision-os Task does not run until this succeeds, because deploying a Server whose BMC will
// not boot the ISO cannot reach the provisioner.
//
// An OS deployment's Task carries the Boot ISO URL frozen at acceptance. An inspect-hardware
// Task instead resolves the Server's Boot Media when it runs (resolveBootMediaLiveParameter), so
// a user who enables Boot Media after an inspection stopped for attention gets it applied by
// the retry; with Boot Media disabled that Task succeeds without touching the BMC. Before reading
// it, that Task recognizes a Server that a Boot ISO mount booted, which enables its Boot Media: the
// commission that follows restarts the machine, and it is the first moment the provisioner's BMC
// address is sure to be known. A failure to decide is retryable, never taken as disabled.
func (e platformWorkflowStepExecutor) ensureBootMedia(ctx context.Context, input temporalworkflow.StepExecutionInput) temporalworkflow.StepExecutionResult {
	if e.bootMedia == nil {
		return internalStepFailed("boot_media_unavailable", "Boot Media is unavailable in this worker.", false)
	}
	serverID := firstTargetServer(input.Step)
	iso := serverapp.BootISORef{}
	iso.ID, _ = input.Step.Parameters[ensureISOIDParameter].(string)
	iso.URL, _ = input.Step.Parameters[ensureISOURLParameter].(string)
	if serverID == "" {
		return internalStepFailed("boot_media_invalid", "The ensure-boot-media Task has no target Server.", false)
	}
	live, _ := input.Step.Parameters[resolveBootMediaLiveParameter].(bool)
	if live {
		if e.bootISOMounts == nil {
			return internalStepFailed("boot_media_unavailable", "Boot Media is unavailable in this worker.", false)
		}
		if _, err := e.bootISOMounts.Adopt(ctx, serverID); err != nil {
			return withDiagnostic(internalStepFailed("boot_media_ensure_failed", err.Error(), true), bootMediaDiagnostic(serverID, err))
		}
		resolved, enabled, failure := e.liveBootMediaISO(ctx, serverID)
		if failure != nil {
			return *failure
		}
		if !enabled {
			return temporalworkflow.StepExecutionResult{Status: workflowdomain.TaskSucceeded, Progress: 100}
		}
		iso = resolved
	}
	if iso.ID == "" && iso.URL == "" {
		return internalStepFailed("boot_media_not_configured",
			"Boot Media is enabled on the Server, but it had no served Boot ISO when the deployment was accepted. Choose a Boot ISO for the Server's Boot Media, then deploy again.", false)
	}
	if _, err := e.bootMedia.Ensure(ctx, serverID, iso); err != nil {
		// A Boot ISO frozen at acceptance stays unusable, so only a live resolution can be retried.
		if errors.Is(err, serverdomain.ErrBootMediaNotConfigured) {
			return internalStepFailed("boot_media_not_configured", err.Error(), live)
		}
		return withDiagnostic(internalStepFailed("boot_media_ensure_failed", err.Error(), true), bootMediaDiagnostic(serverID, err))
	}
	return temporalworkflow.StepExecutionResult{Status: workflowdomain.TaskSucceeded, Progress: 100}
}

// bootMediaDiagnostic explains a failed ensure for a Task diagnostic (decision 077): its Failure
// Class, the Server, the BMC endpoint and the operation the controller recorded, the redacted
// cause, and what to change before a retry. A rejected account, a refused request, and a Server
// without a BMC, a BMC credential, or a Hypervisor repeat until something changes (permanent); an
// unreachable BMC or Hypervisor is expected to clear (transient); anything else is unknown. The
// Task stays retryable either way, because the user retries after changing what the remediation
// names.
func bootMediaDiagnostic(serverID string, err error) *workflowdomain.TaskDiagnostic {
	var failure *serverdomain.BootMediaError
	errors.As(err, &failure)
	permanent := failure != nil && failure.Permanent
	class := workflowdomain.FailureUnknown
	switch {
	case permanent, errors.Is(err, serverdomain.ErrBootMediaUnsupported), errors.Is(err, serverdomain.ErrNoBMC),
		errors.Is(err, serverdomain.ErrBMCCredentialUnavailable), errors.Is(err, serverdomain.ErrNoHypervisor):
		class = workflowdomain.FailurePermanent
	case errors.Is(err, serverdomain.ErrBMCUnreachable), errors.Is(err, serverdomain.ErrBMCConnectionUnavailable),
		errors.Is(err, context.DeadlineExceeded):
		class = workflowdomain.FailureTransient
	}
	diagnostic := workflowdomain.NewTaskDiagnostic(class, nil)
	diagnostic.Target = serverTarget(serverID)
	diagnostic.Cause = causeChain(err)
	if failure != nil {
		diagnostic.Endpoint, diagnostic.Operation = failure.Endpoint, failure.Operation
	}
	switch {
	case errors.Is(err, serverdomain.ErrBMCUnreachable) && permanent:
		diagnostic.Remediation = "Correct the BMC account in the Server's power settings, then retry this Task."
	case errors.Is(err, serverdomain.ErrBootMediaUnsupported):
		diagnostic.Remediation = "Enable or license the BMC function the cause names, or turn Boot Media off for the Server, then retry this Task."
	case errors.Is(err, serverdomain.ErrBMCCredentialUnavailable):
		diagnostic.Remediation = "Give the Server's provisioner Integration a credential with administrator rights, so it can read the BMC connection, then retry this Task."
	case errors.Is(err, serverdomain.ErrBMCConnectionUnavailable):
		diagnostic.Remediation = "Check that the provisioner is running and reachable from swallow's worker, then retry this Task."
	case class == workflowdomain.FailureTransient:
		diagnostic.Remediation = "Check that the BMC answers from swallow's worker, then retry this Task."
	case errors.Is(err, serverdomain.ErrBootMediaRejected):
		diagnostic.Remediation = "Check the BMC's virtual media (another session or a stale image may hold it), then retry this Task."
	}
	return diagnostic
}

// liveBootMediaISO reads the Server's Boot Media now and resolves its Boot ISO. enabled is false
// when Boot Media is off. A Boot ISO that no longer exists fails retryably, because the user
// can choose or rebuild one and retry; a failure to read the Server is retryable for the same
// reason as a BMC failure. Whether the method can use the ISO (redfish needs its URL, libvirt its
// file) is the ensure's question.
func (e platformWorkflowStepExecutor) liveBootMediaISO(ctx context.Context, serverID string) (serverapp.BootISORef, bool, *temporalworkflow.StepExecutionResult) {
	fail := func(code, message string) (serverapp.BootISORef, bool, *temporalworkflow.StepExecutionResult) {
		result := internalStepFailed(code, message, true)
		return serverapp.BootISORef{}, true, &result
	}
	if e.servers == nil {
		return fail("boot_media_unavailable", "Boot Media is unavailable in this worker.")
	}
	server, err := e.servers.FindByID(ctx, serverID)
	if err != nil {
		return fail("boot_media_ensure_failed", err.Error())
	}
	if server.BootMedia == nil || !server.BootMedia.Enabled {
		return serverapp.BootISORef{}, false, nil
	}
	notConfigured := "Boot Media is enabled on " + server.DisplayName() + ", but its Boot ISO is not served. Choose a Boot ISO for the Server's Boot Media, then retry this Task."
	if e.bootISOs == nil || server.BootMedia.ISOID == "" {
		return fail("boot_media_not_configured", notConfigured)
	}
	image, err := e.bootISOs.Resolve(ctx, server.BootMedia.ISOID)
	switch {
	case errors.Is(err, serverdomain.ErrBootISOUnknown):
		return fail("boot_media_not_configured", notConfigured)
	case errors.Is(err, serverdomain.ErrBootMediaNotConfigured):
		return serverapp.BootISORef{ID: server.BootMedia.ISOID}, true, nil
	case err != nil:
		return fail("boot_media_ensure_failed", err.Error())
	}
	return serverapp.BootISORef{ID: image.ID, URL: image.URL}, true, nil
}

// bootMediaPlanner adds ensure-boot-media Tasks to Workflows that deploy an OS (decisions 047
// and 049). The decision is made when the Workflow is created, from the Server's setting at that
// moment; the Task re-reads the setting when it runs and does nothing if Boot Media was disabled
// since.
type bootMediaPlanner struct {
	servers serverdomain.ServerRepository
	isos    serverdomain.BootISOResolver
}

// withEnsureTasks returns steps with an ensure-boot-media Task inserted before every provision-os
// Task whose Server has Boot Media enabled. The new Task joins the provision Task's Job, targets
// the same Server, carries the id and URL of that Server's chosen Boot ISO frozen for the
// Workflow's lifetime, and the provision Task gains a dependency on it. A Server whose Boot ISO is
// gone gets neither, and one without a URL (no base URL, or its file missing) only the id; the
// ensure Task then fails as boot_media_not_configured when the Server's method cannot use it,
// instead of deploying a host that cannot reach the provisioner. Steps
// of Servers without Boot Media are unchanged, so the Workflow is exactly what it was before Boot
// Media existed. A zero planner returns steps unchanged; an unreadable Server is an error so a
// deploy cannot silently skip its Boot Media.
func (p bootMediaPlanner) withEnsureTasks(ctx context.Context, steps []workflowdomain.Task) ([]workflowdomain.Task, error) {
	if p.servers == nil {
		return steps, nil
	}
	out := make([]workflowdomain.Task, 0, len(steps))
	for _, step := range steps {
		serverID := firstTargetServer(step)
		if step.Kind != "provision-os" || serverID == "" {
			out = append(out, step)
			continue
		}
		server, err := p.servers.FindByID(ctx, serverID)
		if err != nil {
			return nil, fmt.Errorf("read Boot Media of Server %s: %w", serverID, err)
		}
		if server.BootMedia == nil || !server.BootMedia.Enabled {
			out = append(out, step)
			continue
		}
		ensureID := ensureBootMediaTaskKind + "-" + serverID
		isoID, isoURL := "", ""
		if p.isos != nil && server.BootMedia.ISOID != "" {
			image, err := p.isos.Resolve(ctx, server.BootMedia.ISOID)
			switch {
			case err == nil:
				isoID, isoURL = image.ID, image.URL
			case errors.Is(err, serverdomain.ErrBootMediaNotConfigured):
				isoID = server.BootMedia.ISOID
			case errors.Is(err, serverdomain.ErrBootISOUnknown):
			default:
				return nil, fmt.Errorf("resolve Boot ISO of Server %s: %w", serverID, err)
			}
		}
		out = append(out, workflowdomain.Task{
			ID: ensureID, Kind: ensureBootMediaTaskKind, Name: "Ensure Boot Media on " + server.DisplayName(),
			Job: step.Job, Executor: workflowdomain.RunnerKindInternal,
			Targets:    []workflowdomain.ResourceReference{{Kind: "server", ID: serverID}},
			Parameters: map[string]any{ensureISOIDParameter: isoID, ensureISOURLParameter: isoURL},
		})
		step.DependsOn = append(append([]string(nil), step.DependsOn...), ensureID)
		// The provision Task carries the same frozen URL so its boot watch (see
		// bootMediaBootRecoverer) can remount the ISO if the BMC drops it at the power-on.
		parameters := make(map[string]any, len(step.Parameters)+1)
		for key, value := range step.Parameters {
			parameters[key] = value
		}
		parameters[bootMediaISOParameter] = isoURL
		step.Parameters = parameters
		out = append(out, step)
	}
	return out, nil
}
