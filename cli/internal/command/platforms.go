package command

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/maple52046/swallow/cli/internal/client"
)

// newPlatformsCommand groups the Platforms surface plus the live Kubernetes cluster explorer and
// the Slurm views (platforms.md, platforms-kubernetes.md). A Platform is written as a spec:
// `create` declares one, `set-spec` changes it, and `delete` declares it absent. Creating it and
// destructive changes answer with a Change Plan: --approve approves it with the write, and
// otherwise `plans approve` does.
func newPlatformsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "platforms",
		Short: "Create and manage Kubernetes and Slurm platforms",
	}
	cmd.AddCommand(
		platformsListCmd(),
		platformsGetCmd(),
		platformsCreateCmd(),
		platformsSetSpecCmd(),
		platformsUpdateCmd(),
		platformsDeleteCmd(),
		platformsSetPoolCmd(),
		platformsSyncCmd(),
		platformsSyncAllCmd(),
		platformsSlurmCmd(),
		platformsSlurmRequirementsCmd(),
		platformsGPUOperatorCmd(),
		platformsNodeProblemDetectorCmd(),
		platformsHardwareCountersCmd(),
		platformsNodesCmd(),
		platformsGroupsCmd(),
		platformsPartitionsCmd(),
		platformsKubernetesCmd(),
	)
	return cmd
}

// platformsGPUOperatorCmd groups the swallow-managed AMD GPU Operator of a Kubernetes Platform
// (platforms.md, "Manage The GPU Operator"; decision 062). The operator is the spec's
// settings.gpuOperator: `set` and `uninstall` read the Platform and write its spec back with the
// setting changed, at the generation they read. Turning the operator on converges at once;
// changing or turning it off answers with a Change Plan, which --approve approves with the write.
func platformsGPUOperatorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gpu-operator",
		Short: "Install, change, or uninstall a Kubernetes platform's AMD GPU Operator",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "releases",
		Short: "List the AMD GPU Operator releases Swallow ships (version and DRA driver choices)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return getJSON(cmd, "platforms/gpu-operator/releases", nil)
		},
	})
	set := &cobra.Command{
		Use:   "set <platformId>",
		Short: "Install or change the GPU Operator from a JSON/YAML settings body",
		Long: "Install or change the GPU Operator from a JSON/YAML settings body.\n\n" +
			"The body is the gpuOperator setting of the platforms contract: enabled (required),\n" +
			"version, allocationMode (device-plugin or dra), draDriverVersion, resourceNaming\n" +
			"(single or mixed), nodeLabeller, metricsExporter, and autoNodeRemediation. Omitted\n" +
			"fields take the documented defaults. No field names nodes: the operator manages every\n" +
			"node its Node Feature Discovery marks as an AMD GPU node. Switching the allocation mode\n" +
			"is refused while a Pod still uses an AMD GPU.\n\n" +
			"Omitted, autoNodeRemediation lets the operator taint, drain, reboot, and test a node\n" +
			"whose AMD GPU checks report a problem whenever metricsExporter and the platform's Node\n" +
			"Problem Detector are both on; false turns it off. true is refused while either is off.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return updatePlatformSetting(cmd, args[0], "gpuOperator", func(current any) (any, error) {
				return keepRemediationMappings(current, body), nil
			})
		},
	}
	set.Long += "\n\n" +
		"remediationMappings changes how Auto Node Remediation repairs each node condition, or makes\n" +
		"it repair one more, such as a custom rule's (platforms.md \"Remediation Mappings\"). A body\n" +
		"without it keeps the stored mappings; [] removes them. Changing them while remediation runs\n" +
		"answers with a Change Plan."
	addFileFlag(set, "GPU Operator settings (enabled, version, allocationMode, draDriverVersion, resourceNaming, nodeLabeller, metricsExporter, autoNodeRemediation, remediationMappings)")
	addApproveFlag(set)
	uninstall := &cobra.Command{
		Use:   "uninstall <platformId>",
		Short: "Uninstall the GPU Operator; the platform keeps running (answers with a Change Plan)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return updatePlatformSetting(cmd, args[0], "gpuOperator", func(current any) (any, error) {
				return keepRemediationMappings(current, map[string]any{"enabled": false}), nil
			})
		},
	}
	addApproveFlag(uninstall)
	cmd.AddCommand(set, uninstall)
	return cmd
}

// keepRemediationMappings returns the gpuOperator setting a write sends: next, with the stored
// setting's remediationMappings carried over when next is an object that does not name them, so
// set and uninstall never drop them by omission. Anything else is sent as given for the API to judge.
func keepRemediationMappings(current, next any) any {
	stored, _ := current.(map[string]any)
	written, ok := next.(map[string]any)
	if !ok || stored["remediationMappings"] == nil {
		return next
	}
	if _, named := written["remediationMappings"]; named {
		return next
	}
	kept := make(map[string]any, len(written)+1)
	for key, value := range written {
		kept[key] = value
	}
	kept["remediationMappings"] = stored["remediationMappings"]
	return kept
}

// platformsNodeProblemDetectorCmd turns the Node Problem Detector of a Kubernetes Platform on or off
// and sets its custom rules (platforms.md "Node Problem Detector", "Custom Monitors"). It is the
// spec's settings.nodeProblemDetector: `enable` and `disable` read the Platform and write its spec
// back with that setting changed, at the generation they read, keeping its custom monitors unless
// `enable --npd-rules-file` replaces them. Turning it off answers with a Change Plan; so does turning
// it on when that also turns the GPU Operator's Auto Node Remediation on. --approve approves either
// with the write.
func platformsNodeProblemDetectorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "node-problem-detector",
		Short: "Turn a Kubernetes platform's Node Problem Detector on or off, and set its custom rules",
		Long: "Turn a Kubernetes platform's Node Problem Detector on or off. The detector runs on every\n" +
			"node of the cluster and reports kernel and filesystem problems as node conditions.\n\n" +
			"Either change deploys the platform again; nodes and workloads keep running. Turning it\n" +
			"off also removes the node conditions it set, so it answers with a Change Plan. Turning it\n" +
			"on answers with one too when the platform's GPU Operator runs its Device Metrics Exporter\n" +
			"and leaves autoNodeRemediation to its default: the operator then remediates the nodes the\n" +
			"detector's AMD GPU checks report. Both keep the detector's custom rules.",
	}
	enable := &cobra.Command{
		Use:   "enable <platformId>",
		Short: "Install the Node Problem Detector on every node, optionally replacing its custom rules",
		Long: "Install the Node Problem Detector on every node, or keep it on.\n\n" +
			"--npd-rules-file replaces the detector's custom rules with a JSON/YAML list of custom\n" +
			"monitors, the customMonitors of the platforms contract: each has a name, a kind\n" +
			"(system-log or custom-plugin), a target (all or gpu), config (the detector's monitor\n" +
			"configuration), and for custom-plugin the scripts it runs, mounted at /custom-config/<name>.\n" +
			"[] removes them. Changing the rules of a running detector deploys it again without a\n" +
			"Change Plan. The scripts run as root in a privileged container on the nodes, so only an\n" +
			"owner of the platform's Pool or an admin may change them; rules edited in the cluster are\n" +
			"replaced by the next deploy.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rules, replace, err := readDocumentFlag(cmd, "npd-rules-file")
			if err != nil {
				return err
			}
			monitors, isList := rules.([]any)
			if replace && !isList {
				return fmt.Errorf("--npd-rules-file must hold a list of custom monitors")
			}
			return updatePlatformSetting(cmd, args[0], "nodeProblemDetector", func(current any) (any, error) {
				detector := detectorSetting(current)
				detector["enabled"] = true
				switch {
				case !replace:
				case len(monitors) == 0:
					delete(detector, "customMonitors")
				default:
					detector["customMonitors"] = monitors
				}
				return detector, nil
			})
		},
	}
	enable.Flags().String("npd-rules-file", "", "JSON/YAML list of custom monitors that replaces the detector's custom rules ('-' for stdin)")
	addApproveFlag(enable)
	disable := &cobra.Command{
		Use:   "disable <platformId>",
		Short: "Remove the Node Problem Detector and its node conditions (answers with a Change Plan)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return updatePlatformSetting(cmd, args[0], "nodeProblemDetector", func(current any) (any, error) {
				detector := detectorSetting(current)
				detector["enabled"] = false
				return detector, nil
			})
		},
	}
	addApproveFlag(disable)
	cmd.AddCommand(enable, disable)
	return cmd
}

// detectorSetting reads a stored nodeProblemDetector setting as the object a write sends: the older
// bare boolean becomes {enabled}, and a missing or other value an empty object.
func detectorSetting(current any) map[string]any {
	switch setting := current.(type) {
	case map[string]any:
		return setting
	case bool:
		return map[string]any{"enabled": setting}
	default:
		return map[string]any{}
	}
}

// platformsHardwareCountersCmd switches Omnistat's GPU hardware counters (glossary Omnistat Hardware
// Counters) on a deployed Slurm Platform (platforms.md "Omnistat"). They are the spec's
// settings.omnistat.hardwareCounters: `enable` and `disable` read the Platform and write its spec
// back with only that field changed, at the generation they read. The change is non-destructive, so
// it starts at once without a Change Plan; a Platform whose spec has no enabled Omnistat is refused
// here, before anything is written.
func platformsHardwareCountersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hardware-counters",
		Short: "Turn Omnistat's GPU hardware counters on or off on a deployed Slurm platform",
		Long: "Turn Omnistat's GPU hardware counters on or off on a deployed Slurm platform. Which counters\n" +
			"Omnistat samples is fixed by Swallow; today it is VALUBusy.\n\n" +
			"A configure-omnistat workflow reconfigures Omnistat on every compute node while the\n" +
			"platform stays active; each exporter restarts and running jobs keep running. Turned on,\n" +
			"a node that cannot collect them keeps its other metrics and reports why; turned off,\n" +
			"every compute node runs Omnistat without them. Read the outcome with `platforms get`\n" +
			"(omnistat.hardwareCounters).",
	}
	for _, change := range []struct {
		use, short string
		wanted     bool
	}{
		{"enable <platformId>", "Collect the hardware counters on every compute node that can", true},
		{"disable <platformId>", "Run Omnistat without the hardware counters on every compute node", false},
	} {
		cmd.AddCommand(&cobra.Command{
			Use:   change.use,
			Short: change.short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return updatePlatformSetting(cmd, args[0], "omnistat", func(current any) (any, error) {
					omnistat, _ := current.(map[string]any)
					if enabled, _ := omnistat["enabled"].(bool); !enabled {
						return nil, fmt.Errorf("platform %s has no Omnistat in its spec, so it has no hardware counters to switch", args[0])
					}
					omnistat["hardwareCounters"] = change.wanted
					return omnistat, nil
				})
			},
		})
	}
	return cmd
}

// updatePlatformSetting reads a Platform and writes its spec back with one setting replaced by what
// change computes from the stored one (nil when the spec has no such setting), at the generation it
// read, and prints the result (the Platform and the Change Plan, if any) and what happens to the
// plan. An error from change refuses the write before anything is sent. Every other part of the
// spec is written back as read. The calling command registers --approve.
func updatePlatformSetting(cmd *cobra.Command, platformID, key string, change func(current any) (any, error)) error {
	c, err := newClient()
	if err != nil {
		return err
	}
	var platform struct {
		Generation int64          `json:"generation"`
		Spec       map[string]any `json:"spec"`
	}
	if err := c.JSON(ctx(cmd), client.Request{Method: "GET", Path: "platforms/" + platformID, Auth: client.AuthBearer}, &platform); err != nil {
		return err
	}
	if platform.Spec == nil {
		return fmt.Errorf("platform %s has no spec yet; wait for the platform controller to adopt it", platformID)
	}
	settings, _ := platform.Spec["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
	}
	value, err := change(settings[key])
	if err != nil {
		return err
	}
	settings[key] = value
	spec := map[string]any{"members": platform.Spec["members"], "settings": settings}
	if preparation := platform.Spec["machinePreparation"]; preparation != nil {
		spec["machinePreparation"] = preparation
	}
	return sendSpecWrite(cmd, "PUT", fmt.Sprintf("platforms/%s/spec", platformID), nil,
		map[string]any{"generation": platform.Generation, "spec": spec})
}

func platformsListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List platforms, optionally filtered by Site",
		RunE: func(cmd *cobra.Command, _ []string) error {
			site, _ := cmd.Flags().GetString("site-id")
			q := newQuery().set("siteId", defaultSite(site)).build()
			return getJSON(cmd, "platforms/", q)
		},
	}
	cmd.Flags().String("site-id", "", "filter by Site (defaults to the global --site)")
	return cmd
}

func platformsGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <platformId>",
		Short: "Get one platform",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return getJSON(cmd, "platforms/"+args[0], nil)
		},
	}
}

func platformsCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a Kubernetes or Slurm platform from a JSON/YAML body (answers with its install plan)",
		Long: "Create a Kubernetes or Slurm platform from a JSON/YAML body: siteId, name, type, and spec\n" +
			"(members with their roles, the type's settings, and an optional machinePreparation). The\n" +
			"platform is validated and stored, and its install is the returned Change Plan. With\n" +
			"--approve the plan is approved with the request and the install starts at once, unless\n" +
			"the Change Plan policy requires a separate approval; otherwise approve it with\n" +
			"`swallow plans approve <planId>`.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendSpecWrite(cmd, "POST", "platforms/", nil, body)
		},
	}
	addFileFlag(cmd, "create body (siteId, name, type, spec: {members, settings, machinePreparation})")
	addApproveFlag(cmd)
	return cmd
}

func platformsSetSpecCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-spec <platformId>",
		Short: "Replace a platform's spec from a JSON/YAML body ({generation, spec})",
		Long: "Replace a platform's spec. The body names the generation the spec was read at (from\n" +
			"`platforms get`) and the new spec. A non-destructive change, such as a new member, is\n" +
			"converged at once; a destructive one answers with a Change Plan, which --approve approves\n" +
			"with the write unless the Change Plan policy requires a separate approval.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendSpecWrite(cmd, "PUT", fmt.Sprintf("platforms/%s/spec", args[0]), nil, body)
		},
	}
	addFileFlag(cmd, "spec change body (generation, spec: {members, settings, machinePreparation})")
	addApproveFlag(cmd)
	return cmd
}

func platformsUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <platformId>",
		Short: "Update name, gpuStackOwner, or monitoringLinks from a JSON/YAML body",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "PATCH", "platforms/"+args[0], nil, body)
		},
	}
	// gpuStackOwner cannot be set back to provisioning while swallow manages a GPU Operator; use
	// `platforms gpu-operator uninstall` instead.
	addFileFlag(cmd, "changed platform fields (name, gpuStackOwner, monitoringLinks)")
	return cmd
}

func platformsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <platformId>",
		Short: "Delete a platform: its uninstall is a Change Plan (--approve starts it at once)",
		Long: "Delete a platform. Its spec is marked absent and its uninstall is the returned Change Plan;\n" +
			"the record is deleted once the uninstall succeeds. With --approve the plan is approved with\n" +
			"the request and the uninstall starts at once, unless the Change Plan policy requires a\n" +
			"separate approval. Deleting a platform already marked absent with the same flags returns\n" +
			"the plan it waits on, approving it with --approve; different flags, or a plan that was\n" +
			"rejected or expired, or an uninstall that failed, propose the uninstall again. While the\n" +
			"uninstall runs nothing changes. A platform whose install never started is deleted at once.\n" +
			"--release-servers also releases the members (with the erase flags), and\n" +
			"--cancel-active-workflows cancels the Workflows holding them first. --record-only deletes\n" +
			"only the record and leaves the hosts as they are.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if recordOnly, _ := cmd.Flags().GetBool("record-only"); recordOnly {
				return sendJSON(cmd, "DELETE", "platforms/"+args[0], newQuery().set("recordOnly", "true").build(), nil)
			}
			release, _ := cmd.Flags().GetBool("release-servers")
			body := map[string]any{"releaseServers": release}
			options := map[string]any{}
			for flag, field := range map[string]string{
				"erase": "erase", "secure-erase": "secureErase", "quick-erase": "quickErase", "unbind-static-ips": "unbindStaticIps",
			} {
				if on, _ := cmd.Flags().GetBool(flag); on {
					options[field] = true
				}
			}
			if len(options) > 0 {
				body["releaseOptions"] = options
			}
			withCancel, err := withCancelActiveWorkflows(cmd, body)
			if err != nil {
				return err
			}
			return sendSpecWrite(cmd, "DELETE", "platforms/"+args[0], nil, withCancel)
		},
	}
	addApproveFlag(cmd)
	cmd.Flags().Bool("record-only", false, "delete only the record; the hosts are left as they are")
	cmd.Flags().Bool("release-servers", false, "release every member to the provider in the uninstall")
	cmd.Flags().Bool("unbind-static-ips", false, "unbind static IPs on release (requires --release-servers)")
	addEraseFlags(cmd)
	addCancelActiveWorkflowsFlag(cmd)
	return cmd
}

// platformsSetPoolCmd moves a Platform with every one of its Servers to one Pool (platforms.md,
// "Move A Platform To Another Pool"). It is the only way a Server a Platform claims changes Pool:
// `servers placement` refuses a Pool change for it. Exactly one of --pool and --clear-pool is
// required, so a forgotten flag never takes a Platform out of its Pool; the route is admin-only.
func platformsSetPoolCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-pool <platformId>",
		Short: "Move a platform with all its Servers to another Pool (admins only)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			pool, _ := cmd.Flags().GetString("pool")
			clearPool, _ := cmd.Flags().GetBool("clear-pool")
			if (pool != "") == clearPool {
				return fmt.Errorf("pass exactly one of --pool and --clear-pool")
			}
			body := map[string]any{"poolId": nil}
			if pool != "" {
				body["poolId"] = pool
			}
			return sendJSON(cmd, "PUT", fmt.Sprintf("platforms/%s/pool", args[0]), nil, body)
		},
	}
	cmd.Flags().String("pool", "", "move every Server of the platform to this Pool id")
	cmd.Flags().Bool("clear-pool", false, "take every Server of the platform out of every Pool (admins only then)")
	return cmd
}

func platformsSyncCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync <platformId>",
		Short: "Sync one platform's membership now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendJSON(cmd, "POST", fmt.Sprintf("platforms/%s/sync", args[0]), nil, nil)
		},
	}
}

func platformsSyncAllCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync-all",
		Short: "Sync membership for every platform",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return sendJSON(cmd, "POST", "platforms/sync", nil, nil)
		},
	}
}

func platformsSlurmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "slurm <platformId>",
		Short: "Read a Slurm platform's live cluster state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return getJSON(cmd, fmt.Sprintf("platforms/%s/slurm", args[0]), nil)
		},
	}
}

func platformsSlurmRequirementsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "slurm-requirements",
		Short: "Read or set the system-wide Slurm deployment requirement",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "get",
		Short: "Read the Slurm deployment requirement policy",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return getJSON(cmd, "platforms/deployment-requirements/slurm", nil)
		},
	})
	set := &cobra.Command{
		Use:   "set",
		Short: "Replace the Slurm deployment requirement from a JSON/YAML body",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "PUT", "platforms/deployment-requirements/slurm", nil, body)
		},
	}
	addFileFlag(set, "policy body ({minimumResources: {cpuCores, memoryMiB, storageGB}} or {minimumResources: null})")
	cmd.AddCommand(set)
	return cmd
}
