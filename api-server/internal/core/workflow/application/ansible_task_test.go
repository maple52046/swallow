package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
)

// fakeAnsibleRunner runs a fake playbook: it records the input, reports its streamed events (one
// changed result unless events is set), and either returns result data, fails, or waits until
// canceled.
type fakeAnsibleRunner struct {
	mu      sync.Mutex
	input   workflowdomain.RunnerInput
	fail    error
	block   bool
	data    map[string]any
	events  []workflowdomain.TaskEvent
	started chan struct{}
}

func (r *fakeAnsibleRunner) Run(ctx context.Context, input workflowdomain.RunnerInput) (workflowdomain.RunnerResult, error) {
	r.mu.Lock()
	r.input = input
	r.mu.Unlock()
	if r.started != nil {
		close(r.started)
	}
	if r.block {
		<-ctx.Done()
		return workflowdomain.RunnerResult{}, ctx.Err()
	}
	return workflowdomain.RunnerResult{Data: r.data}, r.fail
}

func (r *fakeAnsibleRunner) EventsSince(string, int) (workflowdomain.RunProgressDelta, error) {
	if r.events != nil {
		streamed := make([]workflowdomain.StreamedTaskEvent, len(r.events))
		for i, event := range r.events {
			streamed[i] = workflowdomain.StreamedTaskEvent{Seq: i + 1, TaskEvent: event}
		}
		return workflowdomain.RunProgressDelta{LastSeq: len(streamed), Events: streamed}, nil
	}
	return workflowdomain.RunProgressDelta{
		LastSeq: 1, CurrentTask: "install",
		Events: []workflowdomain.StreamedTaskEvent{{TaskEvent: workflowdomain.TaskEvent{Status: "ok", Changed: true}}},
	}, nil
}

func (r *fakeAnsibleRunner) Logs(context.Context, string) (string, error)   { return "", nil }
func (r *fakeAnsibleRunner) Stderr(context.Context, string) (string, error) { return "", nil }
func (r *fakeAnsibleRunner) Events(context.Context, string) ([]workflowdomain.TaskEvent, error) {
	return nil, nil
}

type stubAnsibleConfigurations struct {
	workflowdomain.AutomationConfigurationRepository
}

func (stubAnsibleConfigurations) FindBySiteID(context.Context, string) (*workflowdomain.AutomationConfiguration, error) {
	return &workflowdomain.AutomationConfiguration{SiteID: "site", Enabled: true, SSHUser: "ubuntu", SSHPort: 22,
		KnownHosts: "static-host ssh-ed25519 AAAA", CredentialSource: workflowdomain.CredentialSourceDeploymentKey}, nil
}

func (stubAnsibleConfigurations) Credential(context.Context, string) (workflowdomain.AutomationCredential, error) {
	return workflowdomain.AutomationCredential{}, nil
}

type stubCatalog struct{}

func (stubCatalog) Resolve(name string) (string, error) { return "/playbooks/" + name, nil }
func (stubCatalog) FetchesArtifacts(string) bool        { return false }
func (stubCatalog) Module(string) string                { return "" }

type stubInventory struct{}

func (stubInventory) Inventory(context.Context, string) (map[string]any, error) {
	return map[string]any{"_meta": map[string]any{"hostvars": map[string]any{"s1": map[string]any{"ansible_host": "10.0.0.1"}}}}, nil
}

type stubGuard struct{ err error }

func (g stubGuard) RequireUnlocked(context.Context, []string) error { return g.err }

type stubSecrets struct {
	workflowdomain.OperationSecretRepository
}

func (stubSecrets) Resolve(context.Context, string) (any, error) { return "s3cret", nil }

type stubScanner struct{}

func (stubScanner) Scan(context.Context, []string, int) (string, error) {
	return "10.0.0.1 ssh-ed25519 BBBB", nil
}

type recordingLive struct {
	mu       sync.Mutex
	external []*workflowdomain.ExternalExecutionReference
	live     []*workflowdomain.TaskLive
	err      error
}

func (l *recordingLive) UpdateLive(_ context.Context, _ TaskRef, external *workflowdomain.ExternalExecutionReference, _ *time.Time, live *workflowdomain.TaskLive) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if external != nil {
		l.external = append(l.external, external)
	}
	if live != nil {
		l.live = append(l.live, live)
	}
	return l.err
}

type recordingEvents struct{ appended int }

func (e *recordingEvents) AppendEvents(_ context.Context, events []workflowdomain.StreamedTaskEvent) error {
	e.appended += len(events)
	return nil
}

func (e *recordingEvents) ListEvents(context.Context, string) ([]workflowdomain.TaskEvent, error) {
	return nil, nil
}

func newAnsibleTaskFixture(t *testing.T, runner *fakeAnsibleRunner, guard stubGuard) (*AnsibleTaskRunner, *recordingLive, *recordingEvents) {
	t.Helper()
	live, events := &recordingLive{}, &recordingEvents{}
	notRetryable := false
	tasks, err := NewAnsibleTaskRunner(stubAnsibleConfigurations{}, stubCatalog{}, runner, events, stubInventory{}, guard,
		stubSecrets{}, stubScanner{}, live, t.TempDir(), workflowdomain.FailureCatalog{
			"gpu_probe_failed": {Class: workflowdomain.FailurePermanent, Remediation: "Repair the GPU.", Retryable: &notRetryable},
		})
	if err != nil {
		t.Fatalf("NewAnsibleTaskRunner: %v", err)
	}
	tasks.streamInterval = time.Millisecond
	return tasks, live, events
}

func ansibleInput() AnsibleTask {
	return AnsibleTask{WorkflowID: "w", SiteID: "site", Generation: 2, Task: workflowdomain.Task{
		ID: "install", Attempt: 3, Targets: []workflowdomain.ResourceReference{{Kind: "server", ID: "s1"}},
		Parameters: map[string]any{"playbook": "deploy-k0s", "extraVars": map[string]any{"x": 1}},
		SecretRefs: map[string]string{"password": "ref"},
	}}
}

func TestAnsibleTaskRunsThePlaybookAndReturnsItsData(t *testing.T) {
	runner := &fakeAnsibleRunner{data: map[string]any{"token": "t"}}
	tasks, live, events := newAnsibleTaskFixture(t, runner, stubGuard{})

	outcome := tasks.Run(context.Background(), ansibleInput())
	if outcome.Status != workflowdomain.TaskSucceeded || outcome.Data["token"] != "t" {
		t.Fatalf("outcome = %+v, want succeeded with the playbook's data", outcome)
	}
	runID := AnsibleRunID("w", "install", 3)
	if outcome.ExternalExecution == nil || outcome.ExternalExecution.ID != runID || len(live.external) != 1 {
		t.Fatalf("reference = %+v (published %d), want run %s published once before the run", outcome.ExternalExecution, len(live.external), runID)
	}
	if runner.input.SecretVars["password"] != "s3cret" || runner.input.PlaybookPath != "/playbooks/deploy-k0s" {
		t.Fatalf("runner input = %+v, want the resolved secret and playbook", runner.input)
	}
	if got := runner.input.Configuration.KnownHosts; got != "10.0.0.1 ssh-ed25519 BBBB\nstatic-host ssh-ed25519 AAAA\n" {
		t.Fatalf("known_hosts = %q, want the scanned key then the Site's entries", got)
	}
	if events.appended == 0 || len(live.live) == 0 || live.live[len(live.live)-1].CurrentTask != "install" {
		t.Fatalf("streamed %d events and %d live updates, want both", events.appended, len(live.live))
	}
}

func TestAnsibleTaskFailures(t *testing.T) {
	failed, _, _ := newAnsibleTaskFixture(t, &fakeAnsibleRunner{fail: errors.New("task failed")}, stubGuard{})
	if outcome := failed.Run(context.Background(), ansibleInput()); outcome.Status != workflowdomain.TaskFailed ||
		outcome.Error.Code != "ansible_failed" || !outcome.Error.Retryable {
		t.Errorf("a failing playbook = %+v, want a retryable ansible_failed", outcome)
	}
	locked, _, _ := newAnsibleTaskFixture(t, &fakeAnsibleRunner{}, stubGuard{err: errors.New("locked")})
	if outcome := locked.Run(context.Background(), ansibleInput()); outcome.Status != workflowdomain.TaskFailed || outcome.Error.Code != "server_locked" {
		t.Errorf("a locked target = %+v, want server_locked before the run", outcome)
	}
	resumed := ansibleInput()
	resumed.Resumed = true
	if outcome := failed.Run(context.Background(), resumed); outcome.Status != workflowdomain.TaskRequiresAttention ||
		outcome.Error.Code != "executor_outcome_unknown" {
		t.Errorf("a resumed attempt = %+v, want executor_outcome_unknown", outcome)
	}
}

// A failed run keeps its message and explains itself: an unknown class, the redacted summary as
// the cause, and the failing task and Server when the streamed results name exactly one.
func TestAnsibleTaskFailureCarriesADiagnostic(t *testing.T) {
	summary := `- s1: task "Join the cluster" failed: token=hunter2 rejected | rc=1`
	failed := func(host, task, status string) workflowdomain.TaskEvent {
		return workflowdomain.TaskEvent{Host: host, Task: task, Status: status}
	}
	cases := []struct {
		name      string
		events    []workflowdomain.TaskEvent
		operation string
		target    *workflowdomain.ResourceReference
	}{
		{"one Server failed", []workflowdomain.TaskEvent{
			failed("s1", "Install packages", "ok"), failed("s1", "Probe the port", "failed"), failed("s1", "Join the cluster", "failed"),
		}, "Join the cluster", &workflowdomain.ResourceReference{Kind: "server", ID: "s1"}},
		{"hosts failed in different tasks", []workflowdomain.TaskEvent{
			failed("s1", "Join the cluster", "failed"), failed("s2", "Gathering Facts", "unreachable"),
		}, "", nil},
		{"hosts failed in the same task", []workflowdomain.TaskEvent{
			failed("s1", "Join the cluster", "failed"), failed("s2", "Join the cluster", "failed"),
		}, "Join the cluster", nil},
		{"a host that is not a target", []workflowdomain.TaskEvent{failed("localhost", "Render the config", "failed")}, "Render the config", nil},
		{"no failed result", []workflowdomain.TaskEvent{}, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tasks, _, _ := newAnsibleTaskFixture(t, &fakeAnsibleRunner{fail: errors.New(summary), events: tc.events}, stubGuard{})
			outcome := tasks.Run(context.Background(), ansibleInput())
			if outcome.Error == nil || outcome.Error.Code != "ansible_failed" || outcome.Error.Message != summary {
				t.Fatalf("error = %+v, want ansible_failed with the runner's summary as the message", outcome.Error)
			}
			diagnostic := outcome.Error.Diagnostic
			if diagnostic == nil {
				t.Fatal("a failed run recorded no diagnostic")
			}
			if diagnostic.FailureClass != workflowdomain.FailureUnknown || diagnostic.Operation != tc.operation {
				t.Errorf("class, operation = %q, %q, want unknown, %q", diagnostic.FailureClass, diagnostic.Operation, tc.operation)
			}
			if (diagnostic.Target == nil) != (tc.target == nil) || (tc.target != nil && *diagnostic.Target != *tc.target) {
				t.Errorf("target = %+v, want %+v", diagnostic.Target, tc.target)
			}
			if !strings.Contains(diagnostic.Cause, `task "Join the cluster" failed: token=[REDACTED] rejected`) {
				t.Errorf("cause = %q, want the redacted summary", diagnostic.Cause)
			}
		})
	}
}

func TestAnsibleTaskCancelStopsTheRun(t *testing.T) {
	runner := &fakeAnsibleRunner{block: true, started: make(chan struct{})}
	tasks, _, _ := newAnsibleTaskFixture(t, runner, stubGuard{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-runner.started
		cancel()
	}()
	if outcome := tasks.Run(ctx, ansibleInput()); outcome.Status != workflowdomain.TaskCanceled {
		t.Fatalf("a canceled run = %+v, want canceled", outcome)
	}
}

func TestNewAnsibleTaskRunnerRequiresEveryDependency(t *testing.T) {
	if _, err := NewAnsibleTaskRunner(stubAnsibleConfigurations{}, stubCatalog{}, &fakeAnsibleRunner{}, &recordingEvents{},
		stubInventory{}, nil, stubSecrets{}, stubScanner{}, &recordingLive{}, "/tmp", nil); err == nil {
		t.Fatal("a runner without the Server Lock guard was built")
	}
}

// A run past its Task's timeout is stopped and fails with task_budget_exceeded, its diagnostic
// carrying the budget, not as a cancel.
func TestAnsibleTaskTimeoutStopsTheRun(t *testing.T) {
	runner := &fakeAnsibleRunner{block: true, started: make(chan struct{})}
	tasks, _, _ := newAnsibleTaskFixture(t, runner, stubGuard{})
	input := ansibleInput()
	input.Task.TimeoutSeconds = 1
	outcome := tasks.Run(context.Background(), input)
	if outcome.Status != workflowdomain.TaskFailed || outcome.Error.Code != TaskBudgetExceededCode || !outcome.Error.Retryable {
		t.Fatalf("a run past its timeout = %+v, want a retryable %s", outcome, TaskBudgetExceededCode)
	}
	if diagnostic := outcome.Error.Diagnostic; diagnostic == nil || diagnostic.BudgetSeconds != 1 || diagnostic.Remediation == "" {
		t.Errorf("diagnostic = %+v, want the 1 s budget and a next step", diagnostic)
	}
}

// A failure whose message carries a code a module declared takes the declared Failure Class,
// remediation, and retryability; the error code stays ansible_failed.
func TestAnsibleTaskAppliesDeclaredFailureCodes(t *testing.T) {
	summary := "- s1: task \"Probe\" failed: [gpu_probe_failed] GPU 3 did not allocate"
	tasks, _, _ := newAnsibleTaskFixture(t, &fakeAnsibleRunner{fail: errors.New(summary)}, stubGuard{})
	outcome := tasks.Run(context.Background(), ansibleInput())
	if outcome.Error == nil || outcome.Error.Code != "ansible_failed" || outcome.Error.Retryable {
		t.Fatalf("error = %+v, want a non-retryable ansible_failed", outcome.Error)
	}
	if diagnostic := outcome.Error.Diagnostic; diagnostic.FailureClass != workflowdomain.FailurePermanent || diagnostic.Remediation != "Repair the GPU." {
		t.Errorf("diagnostic = %+v, want the declared class and remediation", diagnostic)
	}
}
