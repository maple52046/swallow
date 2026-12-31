package app

import (
	"context"
	"errors"
	"fmt"
	"testing"

	workflowdomain "github.com/maple52046/swallow/internal/core/workflow/domain"
)

// siteAutomation is a Site whose automation maps exactly the Workflow kinds in mappings.
type siteAutomation struct {
	workflowdomain.AutomationConfigurationRepository
	mappings map[workflowdomain.WorkflowKind]string
}

func (a siteAutomation) FindBySiteID(_ context.Context, siteID string) (*workflowdomain.AutomationConfiguration, error) {
	return &workflowdomain.AutomationConfiguration{
		SiteID: siteID, Enabled: true, CredentialSource: workflowdomain.CredentialSourceDeploymentKey,
		PlaybookMappings: a.mappings,
	}, nil
}

// releaseCatalog registers the playbooks in names and refuses every other, as the manifest catalog
// does.
type releaseCatalog struct{ names map[string]bool }

func (c releaseCatalog) Resolve(name string) (string, error) {
	if !c.names[name] {
		return "", fmt.Errorf("%w: %s", workflowdomain.ErrPlaybookNotAllowed, name)
	}
	return name + ".yml", nil
}
func (releaseCatalog) FetchesArtifacts(string) bool { return false }
func (releaseCatalog) Module(string) string         { return "" }

// A Kubernetes deploy runs the release's deploy-kubernetes playbook unless the Site's
// playbookMappings map the kind to another registered playbook: a Site with the bootstrap's empty
// mappings deploys, a Site that chose a playbook keeps it, and a mapping to a playbook the release
// does not ship refuses the deployment while it is planned, so the controller reports the refusal
// instead of starting a Workflow that cannot run.
func TestKubernetesDeploymentSelectsItsPlaybook(t *testing.T) {
	tests := []struct {
		name     string
		mappings map[workflowdomain.WorkflowKind]string
		want     string
		wantErr  error
	}{
		{name: "the bundled playbook when the Site maps none", want: deployKubernetesPlaybook},
		{name: "the Site's mapping when it has one",
			mappings: map[workflowdomain.WorkflowKind]string{deployKubernetesKind: "deploy-kubernetes-site"}, want: "deploy-kubernetes-site"},
		{name: "a mapped playbook the release does not ship",
			mappings: map[workflowdomain.WorkflowKind]string{deployKubernetesKind: "deploy-kubernetes-retired"}, wantErr: workflowdomain.ErrPlaybookNotAllowed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			launcher := platformDeploymentLauncher{
				operations: newTestExecutionService(slurmTestServers{}, siteAutomation{mappings: tc.mappings},
					releaseCatalog{names: map[string]bool{deployKubernetesPlaybook: true, "deploy-kubernetes-site": true}}, testModules(t).workflowKinds),
				monitoring: platformMonitoringAccess{publicURL: "http://10.170.168.20"},
			}
			prepared, err := launcher.PrepareDeployment(context.Background(), kubernetesLaunch(nil, nil))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("PrepareDeployment() error = %v, want %v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			install := findTask(t, prepared.(*preparedPlatformDeployment).workflow.Steps, installPlatformStepID)
			if install.Parameters["playbook"] != tc.want {
				t.Errorf("install-platform playbook = %v, want %q", install.Parameters["playbook"], tc.want)
			}
		})
	}
}
