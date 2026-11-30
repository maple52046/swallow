package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/maple52046/swallow/internal/core/convergence"
	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/core/store"
)

const (
	// PlatformResourceKind is the resource kind of a Platform in Change Plans and conditions.
	PlatformResourceKind = "platform"
	// PlatformControllerName is the controller that converges Platforms to their spec.
	PlatformControllerName = "platform"
)

var (
	// ErrPlatformNotAdopted means the Platform has no spec yet: the platform controller adopts it
	// from its deployment at its first observation.
	ErrPlatformNotAdopted = errors.New("platform has no spec yet")
	// ErrUnsupportedChange means a write asks for a non-destructive change swallow has no automation
	// for yet (desired-state-model §5.2).
	ErrUnsupportedChange = errors.New("swallow cannot carry out this platform change yet")
	// ErrPlatformRemoving means the Platform's uninstall has started, so its spec no longer changes.
	ErrPlatformRemoving = errors.New("platform is being removed")
	// ErrBlockedChange means a non-destructive write the Platform's module refuses, with its reasons
	// (for example a node joining the control plane, which swallow does not scale).
	ErrBlockedChange = errors.New("swallow refuses this platform change")
)

// unsupportedBlocker is the blocker a Change Plan carries for a destructive action swallow has no
// automation for yet.
func unsupportedBlocker(action string) string {
	return "swallow cannot carry out " + action + " yet"
}

// PlatformSpecService writes Platform specs (desired-state-model §5.2). Creating a Platform and
// every destructive change propose a Change Plan in the transaction that writes the spec; a
// non-destructive change is written alone and the platform controller converges it. The Servers a
// spec names are claimed in the same transaction.
type PlatformSpecService struct {
	transactor store.Transactor
	platforms  platformdomain.PlatformRepository
	specs      platformdomain.PlatformSpecStore
	claims     serverdomain.PlatformClaimStore
	deploy     *DeployService
	records    *PlatformService
	plans      *convergence.ChangePlanService
	requester  convergence.Requester
	modules    map[platformdomain.PlatformType]platformdomain.PlatformModule
	now        func() time.Time
}

// NewPlatformSpecService wires the service. claims is required: the members a spec names are claimed,
// and members it drops before they were installed released, in the transaction that writes it.
// requester may be nil (tests): the controller then converges a non-destructive change at its next
// resync.
func NewPlatformSpecService(
	transactor store.Transactor,
	platforms platformdomain.PlatformRepository,
	specs platformdomain.PlatformSpecStore,
	claims serverdomain.PlatformClaimStore,
	deploy *DeployService,
	records *PlatformService,
	plans *convergence.ChangePlanService,
	requester convergence.Requester,
	modules map[platformdomain.PlatformType]platformdomain.PlatformModule,
) *PlatformSpecService {
	return &PlatformSpecService{
		transactor: transactor, platforms: platforms, specs: specs, claims: claims, deploy: deploy,
		records: records, plans: plans, requester: requester, modules: modules,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// CreatePlatformSpecInput is a new Platform declared by its spec.
type CreatePlatformSpecInput struct {
	SiteID      string
	Name        string
	Type        platformdomain.PlatformType
	Spec        platformdomain.PlatformSpec
	RequestedBy string
	// ApprovedBy is the user who approved the install with the request (the dashboard's confirmed
	// dialog, the CLI's flag); empty leaves its Change Plan waiting for approval.
	ApprovedBy string
}

// SpecWriteResult is a written spec: the Platform as stored, and the Change Plan it waits on when
// the change is destructive.
type SpecWriteResult struct {
	Platform *platformdomain.Platform
	Plan     *convergence.ChangePlan
	// Warnings are what validating the spec found worth telling without refusing it (decision 083).
	Warnings []string
}

// Create validates a new Platform as a deployment would, then stores it at generation 1 with its
// members claimed and its install proposed as a Change Plan, approved with the request when
// input.ApprovedBy names its user and the Change Plan policy allows it. Nothing touches a machine
// until the plan is approved; the platform controller is woken once the write is committed.
func (s *PlatformSpecService) Create(ctx context.Context, input CreatePlatformSpecInput) (*SpecWriteResult, error) {
	module, err := s.module(input.Type)
	if err != nil {
		return nil, err
	}
	spec := input.Spec.Clone()
	spec.Desired = platformdomain.PlatformPresent
	if spec, err = s.deploy.assignGeneratedTemplates(ctx, module, input.Name, spec); err != nil {
		return nil, err
	}
	if err := s.deploy.checkTemplatePools(ctx, module, nil, spec); err != nil {
		return nil, err
	}
	deploy, err := s.deploy.inputFromSpec(module, input.SiteID, input.Name, spec)
	if err != nil {
		return nil, err
	}
	deploy.RequestedBy = input.RequestedBy
	prepared, err := s.deploy.preflightDeploy(ctx, deploy)
	if err != nil {
		return nil, err
	}
	platform := prepared.platform
	changes, err := module.Changes(nil, spec)
	if err != nil {
		return nil, err
	}
	if err := templateChanges(ctx, s.deploy.templates, false, spec, &changes); err != nil {
		return nil, err
	}
	setSpec(platform, &spec)
	var plan *convergence.ChangePlan
	err = s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.claim(ctx, platform.ID, spec); err != nil {
			return err
		}
		if err := s.platforms.Create(ctx, platform); err != nil {
			return err
		}
		plan, err = s.plans.Propose(ctx, platformRef(platform.ID), s.draft(platform.ID, platform.Generation, spec, changes, nil), input.ApprovedBy)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.wake(ctx, platform.ID)
	return &SpecWriteResult{Platform: platform, Plan: plan, Warnings: prepared.Warnings()}, nil
}

// wake asks the platform controller, which runs in the worker, to converge now, after a spec write
// committed: it carries out a non-destructive change or an approved plan, and for a plan that waits
// it reports why in the realized Condition at once instead of at its next resync. A failed request
// is only logged: the controller still converges the Platform at its next resync.
func (s *PlatformSpecService) wake(ctx context.Context, platformID string) {
	if s.requester == nil {
		return
	}
	if err := s.requester.Request(ctx, PlatformControllerName); err != nil {
		slog.Warn("request platform convergence after a spec write", "platformId", platformID, "error", err)
	}
}

// UpdateSpec replaces a Platform's spec when expectedGeneration is still current
// (platformdomain.ErrGenerationConflict otherwise). A change to an immutable field is refused, as
// is a non-destructive change swallow cannot carry out yet; a destructive one is proposed as a
// Change Plan, blocked when swallow cannot carry it out yet, and approved with the write when
// approvedBy names the user who approved it and the Change Plan policy allows it. Once the
// Platform's uninstall has started, even while this request runs, the write is ErrPlatformRemoving.
func (s *PlatformSpecService) UpdateSpec(ctx context.Context, platformID string, expectedGeneration int64, desired platformdomain.PlatformSpec, approvedBy string) (*SpecWriteResult, error) {
	platform, module, err := s.specified(ctx, platformID)
	if err != nil {
		return nil, err
	}
	if realizing := platform.Status.Realizing; realizing != nil && realizing.Spec.Desired == platformdomain.PlatformAbsent {
		return nil, ErrPlatformRemoving
	}
	if platform.Generation != expectedGeneration {
		return nil, platformdomain.ErrGenerationConflict
	}
	spec := desired.Clone()
	spec.Desired = platformdomain.PlatformPresent
	if stored := platform.Spec.MachinePreparation; spec.MachinePreparation.UserData == "" &&
		spec.MachinePreparation.UserDataMode != "" && spec.MachinePreparation.UserDataMode == stored.UserDataMode {
		// A spec is read without its user data, so writing it back keeps the stored value.
		spec.MachinePreparation.UserData = stored.UserData
	}
	if spec, err = s.deploy.assignGeneratedTemplates(ctx, module, platform.Name, spec); err != nil {
		return nil, err
	}
	if err := s.deploy.checkTemplatePools(ctx, module, platform.Spec, spec); err != nil {
		return nil, err
	}
	changes, err := platformdomain.ClassifyChanges(module, platform.Status.Applied, spec, platformdomain.ObservationOf(platform))
	if err != nil {
		return nil, err
	}
	if err := templateChanges(ctx, s.deploy.templates, platform.Status.Applied != nil, spec, &changes); err != nil {
		return nil, err
	}
	if err := s.deploy.queueBlockers(ctx, platform, &changes); err != nil {
		return nil, err
	}
	blocking, refusing := changes.UnsupportedDestructive()
	if !changes.Destructive() && len(changes.Blockers) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrBlockedChange, strings.Join(changes.Blockers, "; "))
	}
	if len(refusing) > 0 {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedChange, refusing)
	}
	blocking = append(unsupportedBlockers(blocking), changes.Blockers...)
	deploy, err := s.deploy.inputFromSpec(module, platform.SiteID, platform.Name, spec)
	if err != nil {
		return nil, err
	}
	deploy.PlatformID = platform.ID
	deploy.changed = addedMembers(platform.Status.Applied, spec)
	prepared, err := s.deploy.preflightDeploy(ctx, deploy)
	if err != nil {
		return nil, err
	}
	result, err := s.write(ctx, platform, expectedGeneration, spec, changes, blocking, approvedBy)
	if result != nil {
		result.Warnings = prepared.Warnings()
	}
	return result, err
}

// unsupportedBlockers words the destructive actions swallow cannot carry out yet as blockers.
func unsupportedBlockers(actions []string) []string {
	blockers := make([]string, 0, len(actions))
	for _, action := range actions {
		blockers = append(blockers, unsupportedBlocker(action))
	}
	return blockers
}

// Delete declares a Platform absent, removed as removal says, and its result says what the request
// did:
//   - A Platform with nothing of swallow's left on its members is deleted at once and its plan
//     withdrawn: its install never started (no deployment Workflow, nothing applied), or its
//     uninstall already succeeded. The result has no Platform.
//   - Otherwise its uninstall is proposed as a Change Plan, approved with the request when approvedBy
//     names its user and the Change Plan policy allows it, and the record is deleted once the
//     uninstall succeeds. A deployment that still runs or failed counts: it may have changed the
//     members, so it is uninstalled too.
//   - For a Platform already marked absent whose plan still waits, the same removal returns that
//     plan, which a non-empty approvedBy approves when it could have been approved on submit; a
//     different removal proposes the uninstall again, which supersedes the plan.
//   - While its uninstall runs, nothing changes: the result is the Platform and its waiting plan, if
//     any. That includes an uninstall the controller starts from the waiting plan while this
//     request runs, so a removal that came too late is never stored beside it.
//   - One marked absent with no plan waiting (rejected, expired, or applied as an uninstall that
//     failed) has its uninstall proposed again at a new generation; the platform controller cancels
//     a failed uninstall that still holds its targets before the new one starts.
//
// A Platform without a spec is ErrPlatformNotAdopted; a spec write that raced this one is
// platformdomain.ErrGenerationConflict, and nothing is written.
func (s *PlatformSpecService) Delete(ctx context.Context, platformID string, removal *platformdomain.PlatformRemoval, approvedBy string) (*SpecWriteResult, error) {
	platform, module, err := s.specified(ctx, platformID)
	if err != nil {
		return nil, err
	}
	lifecycle, err := s.records.readLifecycle(ctx, platform.ID)
	if err != nil {
		return nil, err
	}
	if nothingInstalled(platform, lifecycle) {
		if err := s.withdraw(ctx, platform.ID, "the Platform was deleted with nothing installed"); err != nil {
			return nil, err
		}
		return &SpecWriteResult{}, s.records.Delete(ctx, platform.ID)
	}
	if platform.Spec.Desired == platformdomain.PlatformAbsent {
		plan, err := s.waitingPlan(ctx, platform.ID)
		if err != nil {
			return nil, err
		}
		switch {
		case lifecycle.State == platformdomain.PlatformLifecycleUninstalling:
			return &SpecWriteResult{Platform: platform, Plan: plan}, nil
		case plan != nil && sameRemoval(platform.Spec.Removal, removal):
			if plan, err = s.plans.ApproveResubmitted(ctx, plan, approvedBy); err != nil {
				return nil, err
			}
			return &SpecWriteResult{Platform: platform, Plan: plan}, nil
		}
	}
	spec := platform.Spec.Clone()
	spec.Desired, spec.Removal = platformdomain.PlatformAbsent, removal
	changes, err := platformdomain.ClassifyChanges(module, platform.Status.Applied, spec, platformdomain.ObservationOf(platform))
	if err != nil {
		return nil, err
	}
	result, err := s.write(ctx, platform, platform.Generation, spec, changes, nil, approvedBy)
	if errors.Is(err, ErrPlatformRemoving) {
		// The waiting plan became the uninstall after the lifecycle was read above: like any delete
		// while the uninstall runs, this one changes nothing.
		return &SpecWriteResult{Platform: platform}, nil
	}
	return result, err
}

// write stores a validated spec change: the spec, claims for members it adds, and a Change Plan when
// the change is destructive, approved with the write when approvedBy names its user and the Change
// Plan policy allows it. A non-destructive change instead withdraws an earlier plan. Either way the
// controller is woken once the write commits.
//
// A spec no longer changes once its uninstall has started, so the write is refused with
// ErrPlatformRemoving, and nothing is written, when the transaction finds an uninstall Workflow
// running (refuseWhileUninstalling).
func (s *PlatformSpecService) write(
	ctx context.Context,
	platform *platformdomain.Platform,
	expectedGeneration int64,
	spec platformdomain.PlatformSpec,
	changes platformdomain.PlatformChanges,
	blocking []string,
	approvedBy string,
) (*SpecWriteResult, error) {
	destructive := changes.Destructive()
	var plan *convergence.ChangePlan
	var generation int64
	err := s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.refuseWhileUninstalling(ctx, platform.ID); err != nil {
			return err
		}
		var err error
		if generation, err = s.specs.WriteSpec(ctx, platform.ID, expectedGeneration, spec); err != nil {
			return err
		}
		if spec.Desired == platformdomain.PlatformPresent {
			if err := s.claim(ctx, platform.ID, spec); err != nil {
				return err
			}
			if err := s.releaseDropped(ctx, platform, spec); err != nil {
				return err
			}
		}
		if !destructive {
			return s.withdraw(ctx, platform.ID, fmt.Sprintf("generation %d needs no approval", generation))
		}
		plan, err = s.plans.Propose(ctx, platformRef(platform.ID), s.draft(platform.ID, generation, spec, changes, blocking), approvedBy)
		return err
	})
	if err != nil {
		return nil, err
	}
	platform.Spec, platform.Generation = &spec, generation
	s.wake(ctx, platform.ID)
	return &SpecWriteResult{Platform: platform, Plan: plan}, nil
}

// releaseDropped releases the members the previous spec named that neither the new spec nor the
// applied spec does: they were added and dropped again before any Workflow installed them, so
// nothing on them belongs to the Platform. An applied member keeps its claim until the change that
// removes it is carried out.
func (s *PlatformSpecService) releaseDropped(ctx context.Context, platform *platformdomain.Platform, spec platformdomain.PlatformSpec) error {
	if platform.Spec == nil {
		return nil
	}
	var dropped []string
	for _, member := range platform.Spec.Members {
		if _, kept := spec.Member(member.ServerID); kept {
			continue
		}
		if applied := platform.Status.Applied; applied != nil {
			if _, installed := applied.Member(member.ServerID); installed {
				continue
			}
		}
		if realizing := platform.Status.Realizing; realizing != nil {
			// A Workflow may be installing it right now; the controller releases it once it is not.
			if _, installing := realizing.Spec.Member(member.ServerID); installing {
				continue
			}
		}
		dropped = append(dropped, member.ServerID)
	}
	if len(dropped) == 0 {
		return nil
	}
	return s.claims.ReleaseServerClaims(ctx, platform.ID, dropped)
}

// claim claims every member of spec for the Platform; a member it already claims is left as it is.
// Members a spec drops keep their claim until the change that removes them is carried out, unless
// they were never installed (releaseDropped).
func (s *PlatformSpecService) claim(ctx context.Context, platformID string, spec platformdomain.PlatformSpec) error {
	if len(spec.Members) == 0 {
		return nil
	}
	return s.claims.ClaimForPlatform(ctx, platformID, spec.MemberIDs(), s.now())
}

func (s *PlatformSpecService) withdraw(ctx context.Context, platformID, reason string) error {
	return s.plans.Withdraw(ctx, platformRef(platformID), reason)
}

// refuseWhileUninstalling returns ErrPlatformRemoving when an uninstall Workflow of the Platform
// has started and not ended. It must run first in the transaction that writes the spec, so the check
// and the write read one snapshot. An uninstall the platform controller applies concurrently cannot
// slip between them: either its transaction committed before that snapshot and is seen here, or it
// moved the Change Plan this write supersedes or withdraws, so the two transactions conflict and the
// store retries this one, which then sees the Workflow. A rerun of a failed uninstall moves no plan,
// so one that commits during the write is not seen; the controller still holds the new plan until
// that rerun ends, and it never runs beside it.
func (s *PlatformSpecService) refuseWhileUninstalling(ctx context.Context, platformID string) error {
	lifecycle, err := s.records.readLifecycle(ctx, platformID)
	if err != nil {
		return err
	}
	if lifecycle.State == platformdomain.PlatformLifecycleUninstalling {
		return ErrPlatformRemoving
	}
	return nil
}

// waitingPlan is the Platform's unfinished Change Plan, or nil when it has none still within its
// validity period: a plan past its time is as good as expired (the expiry controller ends it), and
// proposing a new one supersedes it.
func (s *PlatformSpecService) waitingPlan(ctx context.Context, platformID string) (*convergence.ChangePlan, error) {
	plans, err := s.plans.List(ctx, convergence.ChangePlanFilter{Resource: platformRef(platformID), States: unfinishedPlanStates})
	if err != nil {
		return nil, err
	}
	if len(plans) == 0 || !s.now().Before(plans[0].ExpiresAt) {
		return nil, nil
	}
	return plans[0], nil
}

// unfinishedPlanStates are the states of a Change Plan that may still be carried out.
var unfinishedPlanStates = []convergence.ChangePlanState{convergence.PlanPendingApproval, convergence.PlanApproved}

// nothingInstalled reports whether nothing swallow installed for the Platform can be left on its
// members, so deleting it needs no uninstall: no deployment Workflow was ever started and no spec was
// applied (its install waits for approval, or was approved and not started yet), or its uninstall
// succeeded. A deployment that runs or failed may have changed the members, so it does not count.
func nothingInstalled(platform *platformdomain.Platform, lifecycle platformdomain.LifecycleSnapshot) bool {
	if lifecycle.State == platformdomain.PlatformLifecycleUninstalled {
		return true
	}
	return lifecycle.Deployment == nil && platform.Status.Applied == nil && platform.Status.Realizing == nil
}

// sameRemoval reports whether two removal choices remove a Platform the same way. No choices remove
// the software only, as the zero choices do, and the release options mean nothing unless the members
// are released.
func sameRemoval(a, b *platformdomain.PlatformRemoval) bool {
	return effectiveRemoval(a) == effectiveRemoval(b)
}

// effectiveRemoval is removal as the uninstall would carry it out, the form sameRemoval compares.
func effectiveRemoval(removal *platformdomain.PlatformRemoval) platformdomain.PlatformRemoval {
	if removal == nil {
		return platformdomain.PlatformRemoval{}
	}
	effective := *removal
	if !effective.ReleaseServers {
		effective.ReleaseOptions = platformdomain.ServerReleaseOptions{}
	}
	return effective
}

func (s *PlatformSpecService) draft(platformID string, generation int64, spec platformdomain.PlatformSpec, changes platformdomain.PlatformChanges, blocking []string) convergence.PlanDraft {
	return platformDraft(platformID, generation, s.now(), spec, changes, blocking)
}

func (s *PlatformSpecService) module(platformType platformdomain.PlatformType) (platformdomain.PlatformModule, error) {
	module, ok := s.modules[platformType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", platformdomain.ErrUnsupportedPlatformType, platformType)
	}
	return module, nil
}

// specified loads a Platform that has a spec, with its type's module.
func (s *PlatformSpecService) specified(ctx context.Context, platformID string) (*platformdomain.Platform, platformdomain.PlatformModule, error) {
	platform, err := s.platforms.FindByID(ctx, platformID)
	if err != nil {
		return nil, nil, err
	}
	if platform.Spec == nil {
		return nil, nil, ErrPlatformNotAdopted
	}
	module, err := s.module(platform.Type)
	if err != nil {
		return nil, nil, err
	}
	return platform, module, nil
}

// platformDraft turns classified changes into a plan draft, and the destructive actions swallow
// cannot carry out yet into blockers. A module names a Platform target without its id, which only
// the core knows, so each such target is given the Platform's id.
func platformDraft(platformID string, generation int64, observedAt time.Time, spec platformdomain.PlatformSpec, changes platformdomain.PlatformChanges, blocking []string) convergence.PlanDraft {
	draft := convergence.PlanDraft{Generation: generation, ObservedAt: observedAt}
	if removal := spec.Removal; spec.Desired == platformdomain.PlatformAbsent && removal != nil && removal.ReleaseServers {
		draft.Effects = append(draft.Effects, releaseEffect(len(spec.Members), removal.ReleaseOptions))
	}
	if removal := spec.Removal; spec.Desired == platformdomain.PlatformAbsent && removal != nil && removal.CancelActiveWorkflows {
		draft.Effects = append(draft.Effects, "unfinished Workflows holding the members are canceled first")
	}
	for _, action := range changes.Actions {
		if action.Target.Kind == PlatformResourceKind && action.Target.ID == "" {
			action.Target.ID = platformID
		}
		draft.Actions = append(draft.Actions, action)
		if action.Action == "remove-member" && slices.ContainsFunc(spec.MemberRemovals, func(removal platformdomain.MemberRemoval) bool {
			return removal.ServerID == action.Target.ID
		}) {
			draft.Effects = append(draft.Effects, memberRemovalEffect(spec.MemberRemoval(action.Target.ID)))
		}
	}
	if blocking == nil {
		unsupported, _ := changes.UnsupportedDestructive()
		blocking = append(unsupportedBlockers(unsupported), changes.Blockers...)
	}
	draft.Blockers = append(draft.Blockers, blocking...)
	return draft
}

// releaseEffect is the effect an uninstall that releases its members carries, written for the admin
// who approves it: how many members go back to the provisioner, that releasing removes their
// operating system, whether their disks are erased and their static IP bindings removed, and that the
// Platform record goes once the release succeeds (an approved uninstall always deletes the record).
// members is the number of members the spec names. Recomputing a plan compares actions, not effects,
// so rewording this text never supersedes an approved plan.
func releaseEffect(members int, options platformdomain.ServerReleaseOptions) string {
	subject, their, systems := fmt.Sprintf("%d members are", members), "their", "operating systems"
	if members == 1 {
		subject, their, systems = "1 member is", "its", "operating system"
	}
	disks, bindings := releaseOptionWords(options)
	return fmt.Sprintf("%s released to the provisioner, which removes %s %s; %s disks %s and %s static IP bindings %s. "+
		"The Platform record is deleted once the release succeeds.", subject, their, systems, their, disks, their, bindings)
}

// memberRemovalEffect says, for the admin who approves a removal the spec describes, how long the
// member's running work is waited for, what happens at the timeout, and whether the Server is
// released afterwards, which removes its operating system.
func memberRemovalEffect(removal platformdomain.MemberRemoval) string {
	timeout := time.Duration(removal.DrainTimeoutSeconds) * time.Second
	effect := fmt.Sprintf("server %s: running work is waited for up to %s, then the removal stops with it drained", removal.ServerID, timeout)
	if removal.Force {
		effect = fmt.Sprintf("server %s: running work is waited for up to %s, then canceled", removal.ServerID, timeout)
	}
	if !removal.ReleaseServer {
		return effect + "; it keeps its operating system."
	}
	disks, bindings := releaseOptionWords(removal.ReleaseOptions)
	return fmt.Sprintf("%s; then it is released to the provisioner, which removes its operating system; its disks %s and its static IP bindings %s.",
		effect, disks, bindings)
}

func releaseOptionWords(options platformdomain.ServerReleaseOptions) (disks, bindings string) {
	disks, bindings = "are not erased", "are kept"
	if options.Erase || options.SecureErase || options.QuickErase {
		disks = "are erased"
	}
	if options.UnbindStaticIPs {
		bindings = "are removed"
	}
	return disks, bindings
}

func platformRef(platformID string) convergence.ResourceRef {
	return convergence.ResourceRef{Kind: PlatformResourceKind, ID: platformID}
}

// DeployRequestReader reads a deploy request body into the deploy input; the delivery layer owns the
// request format, which a Platform's spec is rendered in.
type DeployRequestReader func(raw []byte) (DeployPlatformInput, error)

// inputFromSpec renders a spec as the deployment it stands for: the type's module writes the spec as
// a deploy request body, which is read as any deploy request is.
func (s *DeployService) inputFromSpec(module platformdomain.PlatformModule, siteID, name string, spec platformdomain.PlatformSpec) (DeployPlatformInput, error) {
	body := module.DeployRequest(spec)
	body["siteId"], body["name"], body["type"] = siteID, name, string(module.PlatformType())
	raw, err := json.Marshal(body)
	if err != nil {
		return DeployPlatformInput{}, fmt.Errorf("%w: %v", platformdomain.ErrInvalidSpec, err)
	}
	input, err := s.readRequest(raw)
	if err != nil {
		return DeployPlatformInput{}, fmt.Errorf("%w: %v", platformdomain.ErrInvalidSpec, err)
	}
	input.MachinePreparation = spec.MachinePreparation
	stored := spec.Clone()
	input.module, input.spec = module, &stored
	return input, nil
}

// PlatformPlanner computes and carries out Platform Change Plans (decision 076): it classifies the
// spec against what was last applied, and an approved plan becomes the deploy, uninstall, or GPU
// User Workflow the type's module names.
type PlatformPlanner struct {
	platforms    platformdomain.PlatformRepository
	lifecycle    platformdomain.LifecycleReader
	deploy       *DeployService
	uninstall    *UninstallService
	gpuOperators *GPUOperatorService
	modules      map[platformdomain.PlatformType]platformdomain.PlatformModule
}

// NewPlatformPlanner wires the planner. gpuOperators may be nil, which leaves a GPU Operator change
// unapplied.
func NewPlatformPlanner(
	platforms platformdomain.PlatformRepository,
	lifecycle platformdomain.LifecycleReader,
	deploy *DeployService,
	uninstall *UninstallService,
	gpuOperators *GPUOperatorService,
	modules map[platformdomain.PlatformType]platformdomain.PlatformModule,
) *PlatformPlanner {
	return &PlatformPlanner{
		platforms: platforms, lifecycle: lifecycle, deploy: deploy, uninstall: uninstall,
		gpuOperators: gpuOperators, modules: modules,
	}
}

// ResourceKind is "platform".
func (p *PlatformPlanner) ResourceKind() string { return PlatformResourceKind }

// Controller is the platform controller.
func (p *PlatformPlanner) Controller() string { return PlatformControllerName }

// Plan classifies the Platform's spec against its applied spec.
func (p *PlatformPlanner) Plan(ctx context.Context, platformID string) (convergence.PlanDraft, error) {
	platform, changes, err := p.changes(ctx, platformID)
	if err != nil {
		return convergence.PlanDraft{}, err
	}
	return platformDraft(platform.ID, platform.Generation, time.Now().UTC(), *platform.Spec, changes, nil), nil
}

// Held reports whether a deploy or uninstall Workflow of the Platform is still running; a removal
// that cancels unfinished Workflows does not wait for a deployment.
func (p *PlatformPlanner) Held(ctx context.Context, platformID string) (bool, error) {
	if platform, err := p.platforms.FindByID(ctx, platformID); err == nil && platform.Spec != nil &&
		platform.Spec.Desired == platformdomain.PlatformAbsent && platform.Spec.Removal != nil && platform.Spec.Removal.CancelActiveWorkflows {
		snapshots, err := p.lifecycle.Read(ctx, []string{platformID})
		if err != nil {
			return false, err
		}
		return snapshots[platformID].State == platformdomain.PlatformLifecycleUninstalling, nil
	}
	snapshots, err := p.lifecycle.Read(ctx, []string{platformID})
	if err != nil {
		return false, err
	}
	state := snapshots[platformID].State
	return state == platformdomain.PlatformLifecycleDeploying || state == platformdomain.PlatformLifecycleUninstalling, nil
}

// PrepareApply plans the Workflow the approved plan becomes. A deployment is planned here, reading
// providers; an uninstall or GPU Operator change is validated and launched by PersistApply.
func (p *PlatformPlanner) PrepareApply(ctx context.Context, plan *convergence.ChangePlan) (convergence.PreparedApply, error) {
	platform, changes, err := p.changes(ctx, plan.Resource.ID)
	if err != nil {
		return nil, err
	}
	requestedBy := plan.DecidedBy
	switch changes.Realization {
	case platformdomain.RealizeUninstall:
		input := &UninstallPlatformInput{PlatformID: platform.ID, RequestedBy: requestedBy, DeleteRecord: true}
		if removal := platform.Spec.Removal; removal != nil {
			input.ReleaseServers, input.ReleaseOptions, input.CancelActiveWorkflows = removal.ReleaseServers, removal.ReleaseOptions, removal.CancelActiveWorkflows
		}
		return &platformApply{uninstall: input}, nil
	case platformdomain.RealizeDeploy, platformdomain.RealizeHardwareCounters, platformdomain.RealizeScaleIn,
		platformdomain.RealizeScaleOut, platformdomain.RealizeReconfigure:
		prepared, err := PrepareSpecDeployment(ctx, p.deploy, p.modules[platform.Type], platform, requestedBy, changes.Realization)
		if err != nil {
			return nil, err
		}
		return &platformApply{deploy: prepared}, nil
	case platformdomain.RealizeNothing:
		if !changes.NeedsApproval {
			return nil, fmt.Errorf("%w: the plan needs no Workflow", convergence.ErrChangePlanState)
		}
		// Only the node groups' first templates wait on the plan: approving it creates them.
		spec := platform.Spec.Clone()
		return &platformApply{templates: &spec, templatesBy: requestedBy}, nil
	case platformdomain.RealizeGPUOperator:
		input, err := gpuOperatorInput(p.deploy, p.modules[platform.Type], platform, requestedBy)
		if err != nil {
			return nil, err
		}
		return &platformApply{gpuOperator: input}, nil
	default:
		return nil, fmt.Errorf("%w: the plan needs no Workflow", convergence.ErrChangePlanState)
	}
}

// PersistApply writes the Workflow inside the transaction that marks the plan applied.
func (p *PlatformPlanner) PersistApply(ctx context.Context, prepared convergence.PreparedApply) (string, error) {
	apply, ok := prepared.(*platformApply)
	if !ok {
		return "", fmt.Errorf("platform planner cannot persist %T", prepared)
	}
	switch {
	case apply.deploy != nil:
		return p.deploy.Persist(ctx, apply.deploy)
	case apply.uninstall != nil:
		result, err := p.uninstall.Uninstall(ctx, *apply.uninstall)
		if err != nil {
			return "", err
		}
		return result.OperationID, nil
	case apply.templates != nil:
		return "", p.deploy.ensureGeneratedTemplates(ctx, apply.templates, apply.templatesBy)
	case apply.gpuOperator != nil && p.gpuOperators != nil:
		result, err := p.gpuOperators.Configure(ctx, *apply.gpuOperator)
		if err != nil {
			return "", err
		}
		return result.WorkflowID, nil
	default:
		return "", errors.New("GPU Operator changes are unavailable")
	}
}

func (p *PlatformPlanner) changes(ctx context.Context, platformID string) (*platformdomain.Platform, platformdomain.PlatformChanges, error) {
	platform, err := p.platforms.FindByID(ctx, platformID)
	if err != nil {
		return nil, platformdomain.PlatformChanges{}, err
	}
	module, ok := p.modules[platform.Type]
	if !ok || platform.Spec == nil {
		return nil, platformdomain.PlatformChanges{}, ErrPlatformNotAdopted
	}
	changes, err := p.classify(ctx, module, platform, platform.Status.Applied)
	if err != nil {
		return platform, changes, err
	}
	return platform, changes, p.deploy.queueBlockers(ctx, platform, &changes)
}

// classify is the module's classification of platform's spec against applied, given what swallow
// observed of its features, plus the templates the spec generates that do not exist yet; the
// controller judges a spec realized by the same changes the plan lists, so it never applies a spec
// whose templates still wait on a Change Plan.
func (p *PlatformPlanner) classify(ctx context.Context, module platformdomain.PlatformModule, platform *platformdomain.Platform, applied *platformdomain.PlatformSpec) (platformdomain.PlatformChanges, error) {
	spec := *platform.Spec
	changes, err := platformdomain.ClassifyChanges(module, applied, spec, platformdomain.ObservationOf(platform))
	if err != nil {
		return changes, err
	}
	return changes, templateChanges(ctx, p.deploy.templates, applied != nil, spec, &changes)
}

// platformApply is a planned Platform Workflow: exactly one field is set.
type platformApply struct {
	deploy      *PreparedDeploy
	uninstall   *UninstallPlatformInput
	gpuOperator *ConfigureGPUOperatorInput
	// templates is a spec whose only approved change is creating its node groups' templates, and
	// templatesBy the User who approved it, recorded as their creator.
	templates   *platformdomain.PlatformSpec
	templatesBy string
}

// WorkflowID is the deploy Workflow's preassigned id; the other Workflows get theirs when written.
func (a *platformApply) WorkflowID() string {
	if a.deploy != nil {
		return a.deploy.WorkflowID()
	}
	return ""
}

// PrepareSpecDeployment plans the deploy Workflow of a Platform's current spec onto the stored
// Platform. The deploy is convergent: members already in the Platform are left as they are.
// realization is RealizeDeploy, RealizeHardwareCounters for a Workflow that reconfigures only the
// feature collecting the hardware counters, RealizeScaleIn for the removal of the members the spec
// drops, RealizeScaleOut for the members it adds, or RealizeReconfigure for a Workflow that only
// reconfigures the deployed Platform.
func PrepareSpecDeployment(
	ctx context.Context,
	deploy *DeployService,
	module platformdomain.PlatformModule,
	platform *platformdomain.Platform,
	requestedBy string,
	realization platformdomain.PlatformRealization,
) (*PreparedDeploy, error) {
	if module == nil || platform.Spec == nil {
		return nil, ErrPlatformNotAdopted
	}
	input, err := deploy.inputFromSpec(module, platform.SiteID, platform.Name, *platform.Spec)
	if err != nil {
		return nil, err
	}
	input.PlatformID, input.RequestedBy, input.realization = platform.ID, requestedBy, realization
	input.changed = addedMembers(platform.Status.Applied, *platform.Spec)
	if realization == platformdomain.RealizeScaleIn {
		input.removals = removedMembers(platform.Status.Applied, *platform.Spec)
	}
	return deploy.Prepare(ctx, input)
}

// gpuOperatorInput is the GPU Operator change the spec's gpuOperator setting asks for; an omitted
// setting is the uninstall intent.
func gpuOperatorInput(deploy *DeployService, module platformdomain.PlatformModule, platform *platformdomain.Platform, requestedBy string) (*ConfigureGPUOperatorInput, error) {
	if module == nil || platform.Spec == nil {
		return nil, ErrPlatformNotAdopted
	}
	input, err := deploy.inputFromSpec(module, platform.SiteID, platform.Name, *platform.Spec)
	if err != nil {
		return nil, err
	}
	settings := platformdomain.GPUOperatorSettings{}
	if input.GPUOperator != nil {
		settings = *input.GPUOperator
	}
	return &ConfigureGPUOperatorInput{PlatformID: platform.ID, Settings: settings, RequestedBy: requestedBy}, nil
}

// ErrNotRescannable means the member is not one whose hardware a rescan redetects: it is not a
// member of the applied spec, or not one that runs workloads with GPUs (a compute member).
var ErrNotRescannable = errors.New("the member's hardware cannot be rescanned")

// Rescan redetects one member's hardware and reconfigures the Platform with it (decision 083): the deploy
// Workflow of the applied spec runs again, non-destructively, and its gate validates only that
// member. It is a user's action, not a spec change. The Platform must have an applied spec, run no
// other deploy or uninstall, and serverID must be one of its compute members.
func (s *PlatformSpecService) Rescan(ctx context.Context, platformID, serverID, requestedBy string) (string, error) {
	platform, module, err := s.specified(ctx, platformID)
	if err != nil {
		return "", err
	}
	applied := platform.Status.Applied
	if applied == nil {
		return "", fmt.Errorf("%w: the Platform has no applied spec yet", ErrNotRescannable)
	}
	member, ok := applied.Member(serverID)
	if !ok || !slices.Contains(member.Roles, "compute") {
		return "", fmt.Errorf("%w: server %s is not a compute member of the Platform", ErrNotRescannable, serverID)
	}
	if platform.Status.Realizing != nil {
		return "", fmt.Errorf("%w: a change of the Platform is being carried out", ErrNotRescannable)
	}
	input, err := s.deploy.inputFromSpec(module, platform.SiteID, platform.Name, *applied)
	if err != nil {
		return "", err
	}
	input.PlatformID, input.RequestedBy, input.realization = platform.ID, requestedBy, platformdomain.RealizeRescan
	input.changed = []string{serverID}
	prepared, err := s.deploy.Prepare(ctx, input)
	if err != nil {
		return "", err
	}
	return s.deploy.Persist(ctx, prepared)
}
