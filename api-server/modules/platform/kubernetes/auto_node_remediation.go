package kubernetes

import (
	"fmt"
	"maps"
	"reflect"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// settingGPUOperator is the Kubernetes setting of the swallow-managed GPU Operator, and
// fieldAutoNodeRemediation its field that lets the operator remediate the nodes the Node Problem
// Detector reports (platforms.md "Auto Node Remediation").
const (
	settingGPUOperator       = "gpuOperator"
	fieldAutoNodeRemediation = "autoNodeRemediation"
)

// AutoNodeRemediation is a Kubernetes Platform's gpuOperator.autoNodeRemediation as it takes
// effect: Enabled reports whether the GPU Operator remediates the nodes on which the Node Problem
// Detector's GPU checks report a problem, and Required that the spec sets it to true rather than
// leaving it to its default. Only the run sees whether a node reaches its GPUs through an SR-IOV
// virtual function, which remediation cannot act on: there a required remediation refuses the
// change, and a default one stays off.
type AutoNodeRemediation struct {
	Enabled  bool
	Required bool
}

// AutoNodeRemediationOf reads spec's gpuOperator.autoNodeRemediation. Remediation acts on the
// conditions the detector's GPU checks set through the operator's metrics exporter, so it is
// eligible only while gpuOperator.enabled, gpuOperator.metricsExporter, and
// nodeProblemDetector.enabled are all true. Omitted or null, it is on whenever it is eligible;
// false turns it off; true while it is not eligible, or a value that is not a boolean, is
// platformdomain.ErrInvalidSpec, which a spec write answers with 400 validation_error.
func AutoNodeRemediationOf(spec platformdomain.PlatformSpec) (AutoNodeRemediation, error) {
	detector, err := NodeProblemDetectorOf(spec)
	if err != nil {
		return AutoNodeRemediation{}, err
	}
	operator, _ := spec.Settings[settingGPUOperator].(map[string]any)
	exporter, _ := operator["metricsExporter"].(bool)
	eligible := platformdomain.SettingEnabled(spec, settingGPUOperator) && exporter && detector.Enabled
	switch value := operator[fieldAutoNodeRemediation].(type) {
	case nil:
		return AutoNodeRemediation{Enabled: eligible}, nil
	case bool:
		if value && !eligible {
			return AutoNodeRemediation{}, fmt.Errorf("%w: gpuOperator.autoNodeRemediation can be true only while gpuOperator.enabled, "+
				"gpuOperator.metricsExporter, and nodeProblemDetector.enabled are all true", platformdomain.ErrInvalidSpec)
		}
		return AutoNodeRemediation{Enabled: value, Required: value}, nil
	default:
		return AutoNodeRemediation{}, fmt.Errorf("%w: gpuOperator.autoNodeRemediation must be true or false", platformdomain.ErrInvalidSpec)
	}
}

// gpuOperatorChanged reports whether the gpuOperator setting changed in anything but
// autoNodeRemediation and remediationMappings, whose changes Changes classifies by their effect.
func gpuOperatorChanged(applied, desired platformdomain.PlatformSpec) bool {
	return !reflect.DeepEqual(withoutRemediation(applied), withoutRemediation(desired))
}

func withoutRemediation(spec platformdomain.PlatformSpec) any {
	operator, ok := spec.Settings[settingGPUOperator].(map[string]any)
	if !ok {
		return spec.Settings[settingGPUOperator]
	}
	operator = maps.Clone(operator)
	delete(operator, fieldAutoNodeRemediation)
	delete(operator, fieldRemediationMappings)
	return operator
}
