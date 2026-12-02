package domain

import "testing"

// Only a Server imported with its OS, on which swallow has not started an OS deployment since,
// still runs the OS it was imported with.
func TestServerRunsImportedOS(t *testing.T) {
	for _, tc := range []struct {
		name       string
		origin     Origin
		deployment *DeploymentStatus
		want       bool
	}{
		{name: "imported", origin: OriginImported, want: true},
		{name: "imported, then deployed by swallow", origin: OriginImported, deployment: &DeploymentStatus{State: DeploymentSucceeded}, want: false},
		{name: "imported, a swallow deployment failed", origin: OriginImported, deployment: &DeploymentStatus{State: DeploymentFailed}, want: false},
		{name: "enrolled by swallow", origin: OriginEnrolled, want: false},
		{name: "discovered by the provisioner", origin: OriginDiscovered, want: false},
		{name: "stored before origins existed", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &Server{Origin: tc.origin, Deployment: tc.deployment}
			if got := server.RunsImportedOS(); got != tc.want {
				t.Errorf("RunsImportedOS() = %v, want %v", got, tc.want)
			}
		})
	}
}
