package kubernetes

import (
	"fmt"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// SettingNodeProblemDetector is the Kubernetes setting that runs the Node Problem Detector on every
// node of the Platform (platforms.md "Node Problem Detector").
const SettingNodeProblemDetector = "nodeProblemDetector"

// NodeProblemDetector is a Kubernetes Platform's nodeProblemDetector setting.
type NodeProblemDetector struct {
	Enabled bool
}

// NodeProblemDetectorOf reads spec's nodeProblemDetector setting. An omitted or null setting is
// off; a boolean stands for {"enabled": <boolean>}; an object needs the boolean "enabled" and no
// other field. Any other value is platformdomain.ErrInvalidSpec, which a spec write answers with
// 400 validation_error.
func NodeProblemDetectorOf(spec platformdomain.PlatformSpec) (NodeProblemDetector, error) {
	switch value := spec.Settings[SettingNodeProblemDetector].(type) {
	case nil:
		return NodeProblemDetector{}, nil
	case bool:
		return NodeProblemDetector{Enabled: value}, nil
	case map[string]any:
		enabled, ok := value["enabled"].(bool)
		if !ok {
			return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector.enabled must be true or false", platformdomain.ErrInvalidSpec)
		}
		for key := range value {
			if key != "enabled" {
				return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector has no field %q", platformdomain.ErrInvalidSpec, key)
			}
		}
		return NodeProblemDetector{Enabled: enabled}, nil
	default:
		return NodeProblemDetector{}, fmt.Errorf("%w: nodeProblemDetector must be a boolean or an object with enabled", platformdomain.ErrInvalidSpec)
	}
}

// NodeProblemDetectorDeployment is what a deployment of desired, over the spec the Platform last
// applied (nil before its first deployment), does with the Node Problem Detector: compose reports
// whether the deployment has a Node Problem Detector Job, and enabled whether that Job installs it
// or removes it. A Platform that neither had it nor wants it gets no Job; one that had it and no
// longer wants it gets the removal, so a failed removal is composed again by the next deployment.
func NodeProblemDetectorDeployment(applied *platformdomain.PlatformSpec, desired platformdomain.PlatformSpec) (compose, enabled bool, err error) {
	wanted, err := NodeProblemDetectorOf(desired)
	if err != nil {
		return false, false, err
	}
	had := NodeProblemDetector{}
	if applied != nil {
		if had, err = NodeProblemDetectorOf(*applied); err != nil {
			return false, false, err
		}
	}
	return wanted.Enabled || had.Enabled, wanted.Enabled, nil
}
