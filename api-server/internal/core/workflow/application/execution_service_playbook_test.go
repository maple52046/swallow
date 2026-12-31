package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
)

// playbookTestAutomation answers every Site with a runnable configuration whose playbookMappings
// are mappings.
type playbookTestAutomation struct {
	workflowdomain.AutomationConfigurationRepository
	mappings map[workflowdomain.WorkflowKind]string
}

func (a playbookTestAutomation) FindBySiteID(_ context.Context, siteID string) (*workflowdomain.AutomationConfiguration, error) {
	return &workflowdomain.AutomationConfiguration{
		SiteID: siteID, Enabled: true, CredentialSource: workflowdomain.CredentialSourceDeploymentKey,
		PlaybookMappings: a.mappings,
	}, nil
}

// releaseTestCatalog lists only the playbooks in names and refuses every other, as the manifest
// catalog does.
type releaseTestCatalog struct{ names []string }

func (c releaseTestCatalog) Resolve(name string) (string, error) {
	if !slices.Contains(c.names, name) {
		return "", fmt.Errorf("%w: %s", workflowdomain.ErrPlaybookNotAllowed, name)
	}
	return "shared/playbooks/" + name + ".yml", nil
}
func (releaseTestCatalog) FetchesArtifacts(string) bool { return false }
func (releaseTestCatalog) Module(string) string         { return "" }

// newPlaybookTestExecutionService serves deployed Servers of a Site whose automation maps mappings,
// in a release that ships the playbooks named.
func newPlaybookTestExecutionService(mappings map[workflowdomain.WorkflowKind]string, playbooks ...string) *ExecutionService {
	return NewExecutionService(artifactTestServers{}, playbookTestAutomation{mappings: mappings}, releaseTestCatalog{names: playbooks},
		workflowdomain.WorkflowKinds{}, nil, nil, nil, artifactTestUnlocked{}, nil, nil)
}

// A built-in kind's playbook is the request's explicit name, else the Site's playbookMappings entry,
// else the launcher's default; whichever names it, the release manifest must list it. So a Site with
// no mappings (the bootstrap default) runs the bundled playbook, and a Site that mapped the kind
// keeps its choice.
func TestPrepareAnsibleStepSelectsThePlaybook(t *testing.T) {
	const kind = workflowdomain.WorkflowKindDeployKubernetes
	siteMapping := map[workflowdomain.WorkflowKind]string{kind: "deploy-kubernetes-site"}
	tests := []struct {
		name     string
		mappings map[workflowdomain.WorkflowKind]string
		input    CreateExecutionInput
		want     string
		wantErr  error
	}{
		{name: "the default when the Site maps none", input: CreateExecutionInput{DefaultPlaybookName: "deploy-kubernetes"}, want: "deploy-kubernetes"},
		{name: "the Site's mapping over the default", mappings: siteMapping,
			input: CreateExecutionInput{DefaultPlaybookName: "deploy-kubernetes"}, want: "deploy-kubernetes-site"},
		{name: "an explicit name over the mapping and the default", mappings: siteMapping,
			input: CreateExecutionInput{PlaybookName: "deploy-kubernetes-explicit", DefaultPlaybookName: "deploy-kubernetes"}, want: "deploy-kubernetes-explicit"},
		{name: "nothing names one", wantErr: ErrInvalidOperation},
		{name: "a mapping the release does not ship", mappings: map[workflowdomain.WorkflowKind]string{kind: "deploy-kubernetes-retired"},
			input: CreateExecutionInput{DefaultPlaybookName: "deploy-kubernetes"}, wantErr: workflowdomain.ErrPlaybookNotAllowed},
		{name: "a default the release does not ship", input: CreateExecutionInput{DefaultPlaybookName: "deploy-kubernetes-retired"},
			wantErr: workflowdomain.ErrPlaybookNotAllowed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := newPlaybookTestExecutionService(tc.mappings, "deploy-kubernetes", "deploy-kubernetes-site", "deploy-kubernetes-explicit")
			input := tc.input
			input.Kind, input.TargetServerIDs = string(kind), []string{"server-1"}
			prepared, err := service.PrepareAnsibleStep(context.Background(), input, "op-1", false)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("PrepareAnsibleStep(%+v) error = %v, want %v", input, err, tc.wantErr)
			}
			if err == nil && prepared.Playbook != tc.want {
				t.Errorf("PrepareAnsibleStep(%+v).Playbook = %q, want %q", input, prepared.Playbook, tc.want)
			}
		})
	}
}

// A refused selection says which setting to fix. The message is behavior here: it is what the
// Platform's realized Condition and the API error show the user, who otherwise learns of the
// refusal only from the worker log.
func TestPlaybookSelectionErrorsNameTheSettingToFix(t *testing.T) {
	const kind = workflowdomain.WorkflowKindDeployKubernetes
	tests := []struct {
		name     string
		mappings map[workflowdomain.WorkflowKind]string
		input    CreateExecutionInput
		wantIn   string
	}{
		{name: "no mapping and no default", wantIn: "the Site's automation playbookMappings"},
		{name: "a mapping the release does not ship", mappings: map[workflowdomain.WorkflowKind]string{kind: "deploy-kubernetes-retired"},
			input:  CreateExecutionInput{DefaultPlaybookName: "deploy-kubernetes"},
			wantIn: `the Site's playbookMappings entry for deploy-kubernetes names "deploy-kubernetes-retired"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := newPlaybookTestExecutionService(tc.mappings, "deploy-kubernetes")
			input := tc.input
			input.Kind, input.TargetServerIDs = string(kind), []string{"server-1"}
			_, err := service.PrepareAnsibleStep(context.Background(), input, "op-1", false)
			if err == nil || !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf("PrepareAnsibleStep(%+v) error = %v, want it to name %q", input, err, tc.wantIn)
			}
		})
	}
}

// Create refuses a built-in kind nothing names a playbook for before anything is stored, as
// PrepareAnsibleStep does.
func TestCreateRefusesAKindWithoutAPlaybook(t *testing.T) {
	service := newPlaybookTestExecutionService(nil, "deploy-kubernetes")
	_, err := service.Create(context.Background(), CreateExecutionInput{
		Kind: string(workflowdomain.WorkflowKindDeployKubernetes), Intent: "deploy", TargetServerIDs: []string{"server-1"},
	})
	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("Create() error = %v, want %v", err, ErrInvalidOperation)
	}
}
