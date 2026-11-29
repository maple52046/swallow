package kubernetes

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
)

// fieldRemediationMappings is the gpuOperator field that changes how the operator remediates each
// node condition (platforms.md "Remediation Mappings").
const fieldRemediationMappings = "remediationMappings"

const (
	maxRemediationMappings = 32
	maxRemediationMessage  = 512
)

var testRecipe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// remediationIntegers are the integer fields of a mapping, by object, with their bounds.
var remediationIntegers = map[string]map[string][2]int{
	"recoveryPolicy":         {"maxAllowedRunsPerWindow": {1, 100}},
	"validationTestsProfile": {"iterations": {1, 100}, "timeoutSeconds": {60, 86400}},
}

// RemediationMappingsOf reads spec's gpuOperator.remediationMappings: each mapping as written,
// without its null fields, once every field is one platforms.md "Remediation Mappings" allows. The
// GPU Operator's run fills in the defaults and the built-in mappings. Omitted, null, or empty is
// nil; an invalid mapping is platformdomain.ErrInvalidSpec, which a spec write answers with 400
// validation_error.
func RemediationMappingsOf(spec platformdomain.PlatformSpec) ([]map[string]any, error) {
	operator, _ := spec.Settings[settingGPUOperator].(map[string]any)
	raw := operator[fieldRemediationMappings]
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, invalidSpec("gpuOperator.remediationMappings must be an array")
	}
	if len(items) > maxRemediationMappings {
		return nil, invalidSpec("gpuOperator.remediationMappings has %d mappings; at most %d are allowed", len(items), maxRemediationMappings)
	}
	var mappings []map[string]any
	seen := map[string]bool{}
	for i, item := range items {
		where := fmt.Sprintf("gpuOperator.remediationMappings[%d]", i)
		mapping, err := remediationMappingOf(where, item)
		if err != nil {
			return nil, err
		}
		condition := mapping["nodeCondition"].(string)
		if seen[condition] {
			return nil, invalidSpec("%s.nodeCondition %q has another mapping", where, condition)
		}
		seen[condition] = true
		mappings = append(mappings, mapping)
	}
	return mappings, nil
}

func remediationMappingOf(where string, raw any) (map[string]any, error) {
	item, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidSpec("%s must be an object", where)
	}
	mapping := map[string]any{}
	for key, value := range item {
		if value == nil {
			continue
		}
		field := where + "." + key
		switch key {
		case "nodeCondition":
			condition, _ := value.(string)
			if !conditionType.MatchString(condition) {
				return nil, invalidSpec("%s must be a letter followed by at most 62 letters and digits", field)
			}
			if slices.Contains(kubeletConditionTypes, condition) {
				return nil, invalidSpec("%s %q is a condition type Kubernetes sets", field, condition)
			}
		case "skipRebootStep", "physicalActionNeeded":
			if _, ok := value.(bool); !ok {
				return nil, invalidSpec("%s must be true or false", field)
			}
		case "notifyRemediationMessage":
			message, ok := value.(string)
			if !ok || !safeRemediationMessage(message) {
				return nil, invalidSpec("%s must be at most %d characters, none of them a single quote, a brace, or a control character", field, maxRemediationMessage)
			}
		case "recoveryPolicy", "validationTestsProfile":
			object, err := remediationObjectOf(field, key, value)
			if err != nil {
				return nil, err
			}
			if len(object) == 0 {
				continue
			}
			value = object
		default:
			return nil, invalidSpec("%s has no field %q", where, key)
		}
		mapping[key] = value
	}
	if _, ok := mapping["nodeCondition"]; !ok {
		return nil, invalidSpec("%s.nodeCondition is required", where)
	}
	return mapping, nil
}

// remediationObjectOf reads a mapping's recoveryPolicy or validationTestsProfile without its null
// fields.
func remediationObjectOf(where, key string, raw any) (map[string]any, error) {
	item, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidSpec("%s must be an object", where)
	}
	object := map[string]any{}
	for name, value := range item {
		if value == nil {
			continue
		}
		field := where + "." + name
		if bounds, ok := remediationIntegers[key][name]; ok {
			number, ok := wholeNumber(value)
			if !ok || number < bounds[0] || number > bounds[1] {
				return nil, invalidSpec("%s must be an integer from %d to %d", field, bounds[0], bounds[1])
			}
			object[name] = number
			continue
		}
		switch key + "." + name {
		case "recoveryPolicy.windowSize":
			text, _ := value.(string)
			window, err := time.ParseDuration(text)
			if err != nil || window < time.Minute || window > 168*time.Hour {
				return nil, invalidSpec("%s must be a duration from 1m to 168h, such as 90m", field)
			}
		case "validationTestsProfile.framework":
			if value != "RVS" {
				return nil, invalidSpec(`%s must be "RVS"`, field)
			}
		case "validationTestsProfile.recipe":
			recipe, _ := value.(string)
			if !testRecipe.MatchString(recipe) {
				return nil, invalidSpec("%s must be letters, digits, '.', '_', and '-', at most 64 characters", field)
			}
		case "validationTestsProfile.stopOnFailure":
			if _, ok := value.(bool); !ok {
				return nil, invalidSpec("%s must be true or false", field)
			}
		default:
			return nil, invalidSpec("%s has no field %q", where, name)
		}
		object[name] = value
	}
	return object, nil
}

// safeRemediationMessage reports whether the operator can quote message into its notification
// script as it is: that script puts it between single quotes in a shell assignment and in YAML,
// and the operator's Workflow controller expands braces.
func safeRemediationMessage(message string) bool {
	if utf8.RuneCountInString(message) > maxRemediationMessage {
		return false
	}
	return !strings.ContainsFunc(message, func(r rune) bool {
		return r == '\'' || r == '{' || r == '}' || unicode.IsControl(r)
	})
}

// wholeNumber returns value as an int when it is a whole number: a spec read from JSON holds every
// number as a float64.
func wholeNumber(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number != math.Trunc(number) || math.Abs(number) > math.MaxInt32 {
			return 0, false
		}
		return int(number), true
	case int:
		return number, true
	case int64:
		return int(number), true
	}
	return 0, false
}
