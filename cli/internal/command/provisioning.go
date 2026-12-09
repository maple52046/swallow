package command

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/maple52046/swallow/cli/internal/client"
)

// newProvisioningCommand groups the OS provisioning surface: OS image catalog
// and metadata, deployment templates, Boot ISOs, Server tags, durable
// deploy/release/recover operations, image verification, network inspection,
// and provisioning tasks (provisioning.md, boot-isos.md, server-tags.md).
//
// The durable operation verbs (`deploy`, `release`, `recover`) map to the
// canonical *-operations endpoints, not the deprecated one-shot routes.
func newProvisioningCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provisioning",
		Short: "Manage OS images, templates, tags, and deployment operations",
	}
	cmd.AddCommand(
		provisioningImagesCmd(),
		provisioningTemplatesCmd(),
		provisioningBootISOsCmd(),
		provisioningTagsCmd(),
		provisioningPreflightCmd(),
		provisioningDeployCmd(),
		provisioningReleaseCmd(),
		provisioningRecoverCmd(),
		provisioningVerifyImageCmd(),
		provisioningNetworksCmd(),
		provisioningTasksCmd(),
	)
	return cmd
}

// -------- OS Images --------

func provisioningImagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "images",
		Short: "List, upload, delete OS images and manage their metadata",
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List OS images for an integration",
		RunE: func(cmd *cobra.Command, _ []string) error {
			integration, _ := cmd.Flags().GetString("integration")
			q := newQuery().set("integrationId", integration).build()
			return getJSON(cmd, "provisioning/images", q)
		},
	}
	list.Flags().String("integration", "", "provisioner integration id")
	_ = list.MarkFlagRequired("integration")
	cmd.AddCommand(list)

	cmd.AddCommand(provisioningImageUploadCmd())

	del := &cobra.Command{
		Use:   "delete",
		Short: "Delete an uploaded custom OS image",
		RunE: func(cmd *cobra.Command, _ []string) error {
			q := imageIdentityQuery(cmd)
			return sendNoContent(cmd, "DELETE", "provisioning/images", q, nil)
		},
	}
	addImageIdentityFlags(del)
	cmd.AddCommand(del)

	cmd.AddCommand(provisioningImageMetadataCmd())
	return cmd
}

// provisioningImageUploadCmd uploads an OS image in the contract's two steps
// (provisioning.md, OS Image Upload): it reads the file once to compute its size
// and SHA-256, records the upload intent with POST /image-uploads, and then
// streams the file to PUT /image-uploads/{id}/content. The api-server forwards
// the content to the provisioner as it arrives and answers once the provisioner
// reports the image fully staged, so the printed image can be deployed. The
// client's request timeout is disabled because the artifact can be multi-gigabyte
// and the contract exempts the upload from the short catalog read timeout.
func provisioningImageUploadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload",
		Short: "Upload a custom OS image to a provisioner",
		RunE: func(cmd *cobra.Command, _ []string) error {
			integration, _ := cmd.Flags().GetString("integration")
			name, _ := cmd.Flags().GetString("name")
			architecture, _ := cmd.Flags().GetString("architecture")
			title, _ := cmd.Flags().GetString("title")
			filetype, _ := cmd.Flags().GetString("filetype")
			baseImage, _ := cmd.Flags().GetString("base-image")
			defaultUser, _ := cmd.Flags().GetString("default-user")
			path, _ := cmd.Flags().GetString("content")

			f, err := os.Open(path)
			if err != nil {
				return fmt.Errorf("open image file: %w", err)
			}
			defer f.Close()
			size, digest, err := fileSizeAndSHA256(f)
			if err != nil {
				return err
			}

			c, err := newUploadClient()
			if err != nil {
				return err
			}
			intent := map[string]any{
				"integrationId": integration,
				"name":          name,
				"architecture":  architecture,
				"sizeBytes":     size,
				"sha256":        digest,
			}
			if title != "" {
				intent["title"] = title
			}
			if filetype != "" {
				intent["filetype"] = filetype
			}
			if baseImage != "" {
				intent["baseImage"] = baseImage
			}
			if defaultUser != "" {
				intent["defaultUser"] = defaultUser
			}
			var created map[string]any
			if err := c.JSON(ctx(cmd), client.Request{
				Method: "POST", Path: "provisioning/image-uploads", Body: intent, Auth: client.AuthBearer,
			}, &created); err != nil {
				return err
			}
			id, _ := created["id"].(string)
			if id == "" {
				return fmt.Errorf("the api-server returned no upload id")
			}

			var out any
			if err := c.PutStream(ctx(cmd), "provisioning/image-uploads/"+url.PathEscape(id)+"/content", f, size, &out); err != nil {
				return err
			}
			return printResult(out)
		},
	}
	cmd.Flags().String("integration", "", "target provisioner integration id")
	cmd.Flags().String("name", "", "user-chosen image name")
	cmd.Flags().String("architecture", "", "CPU architecture, e.g. amd64")
	cmd.Flags().String("title", "", "optional human-readable label")
	cmd.Flags().String("filetype", "", "optional artifact format (provider default when omitted)")
	cmd.Flags().String("base-image", "", "optional OS the image is based on, as <osSystem>/<release>, e.g. rhel/10 (provider default when omitted)")
	cmd.Flags().String("default-user", "", "optional default login user the image's cloud-init creates, e.g. cloud-user")
	cmd.Flags().String("content", "", "path to the image artifact file")
	_ = cmd.MarkFlagRequired("integration")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("architecture")
	_ = cmd.MarkFlagRequired("content")
	return cmd
}

func provisioningImageMetadataCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metadata",
		Short: "Set or clear the metadata swallow keeps for an image (labels, tags, default user)",
	}

	set := &cobra.Command{
		Use:   "set",
		Short: "Replace the metadata (name, osSystem, release, tags, defaultUser) from a JSON/YAML body",
		Long: "Replace the whole metadata from a JSON/YAML body. Omitted fields are cleared, so " +
			"include every value to keep; defaultUser is the login user automation uses on Servers " +
			"deployed with the image.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendNoContent(cmd, "PUT", "provisioning/images/metadata", imageIdentityQuery(cmd), body)
		},
	}
	addImageIdentityFlags(set)
	addFileFlag(set, "metadata fields (name, osSystem, release, tags, defaultUser)")
	cmd.AddCommand(set)

	clear := &cobra.Command{
		Use:   "clear",
		Short: "Remove the metadata, reverting to provider values",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return sendNoContent(cmd, "DELETE", "provisioning/images/metadata", imageIdentityQuery(cmd), nil)
		},
	}
	addImageIdentityFlags(clear)
	cmd.AddCommand(clear)
	return cmd
}

// addImageIdentityFlags registers the query identity every image metadata/delete
// route requires: integration + image + architecture (an imageId may contain a
// slash, so it cannot be a path segment).
func addImageIdentityFlags(cmd *cobra.Command) {
	cmd.Flags().String("integration", "", "provisioner integration id")
	cmd.Flags().String("image", "", "image id")
	cmd.Flags().String("architecture", "", "image architecture")
	_ = cmd.MarkFlagRequired("integration")
	_ = cmd.MarkFlagRequired("image")
	_ = cmd.MarkFlagRequired("architecture")
}

func imageIdentityQuery(cmd *cobra.Command) url.Values {
	integration, _ := cmd.Flags().GetString("integration")
	image, _ := cmd.Flags().GetString("image")
	architecture, _ := cmd.Flags().GetString("architecture")
	return newQuery().
		set("integrationId", integration).
		set("imageId", image).
		set("architecture", architecture).
		build()
}

// -------- Deployment Templates --------

func provisioningTemplatesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "templates",
		Short: "Manage deployment templates and their cloud-init user-data",
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List templates, optionally filtered by Site and integration",
		RunE: func(cmd *cobra.Command, _ []string) error {
			site, _ := cmd.Flags().GetString("site-id")
			integration, _ := cmd.Flags().GetString("integration")
			q := newQuery().set("siteId", defaultSite(site)).set("integrationId", integration).build()
			return getJSON(cmd, "provisioning/templates", q)
		},
	}
	list.Flags().String("site-id", "", "filter by Site (defaults to the global --site)")
	list.Flags().String("integration", "", "filter by integration id")
	cmd.AddCommand(list)

	cmd.AddCommand(&cobra.Command{
		Use:   "get <templateId>",
		Short: "Get one template",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return getJSON(cmd, "provisioning/templates/"+args[0], nil)
		},
	})

	create := &cobra.Command{
		Use:   "create",
		Short: "Create a template from a JSON/YAML body",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "POST", "provisioning/templates", nil, body)
		},
	}
	addFileFlag(create, "template definition (integrationId, name, imageId, deployTarget, network, minimumHardware, userData)")
	cmd.AddCommand(create)

	update := &cobra.Command{
		Use:   "update <templateId>",
		Short: "Update a template from a JSON/YAML body",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "PATCH", "provisioning/templates/"+args[0], nil, body)
		},
	}
	addFileFlag(update, "changed template fields (name, description, imageId, deployTarget, network, minimumHardware)")
	cmd.AddCommand(update)

	cmd.AddCommand(&cobra.Command{
		Use:   "delete <templateId>",
		Short: "Delete a template (refused while a Platform node group installs from it)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendNoContent(cmd, "DELETE", "provisioning/templates/"+args[0], nil, nil)
		},
	})

	cmd.AddCommand(provisioningTemplateUserDataCmd(), provisioningTemplateMinimumHardwareCmd())
	return cmd
}

// provisioningTemplateMinimumHardwareCmd sets or clears a template's optional hardware floor
// (provisioning.md "Deployment Templates"; decision 083): what a Server must have to join a Platform
// node group installed from the template. Both send a PATCH with minimumHardware only; the floor is
// replaced as a whole, so a dimension without a flag sets no floor, and clearing sends every
// dimension null.
func provisioningTemplateMinimumHardwareCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "minimum-hardware",
		Short: "Set or clear the hardware a Server needs to join a node group installed from a template",
		Long: "Set or clear a template's minimum hardware. A Platform spec write that adds a Server to a\n" +
			"node group installed from the template is refused when the Server has less than any value set,\n" +
			"or when its inventory does not report one. Deploying single Servers does not read it.",
	}
	set := &cobra.Command{
		Use:   "set <templateId>",
		Short: "Replace the floor with the dimensions given; the others set no floor",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			minimum := map[string]any{"cpuCores": nil, "memoryMiB": nil, "storageGB": nil, "gpuModel": nil, "gpuCount": nil}
			for flag, key := range map[string]string{"cpu-cores": "cpuCores", "memory-mib": "memoryMiB", "storage-gb": "storageGB", "gpu-count": "gpuCount"} {
				if !cmd.Flags().Changed(flag) {
					continue
				}
				value, _ := cmd.Flags().GetInt(flag)
				if value <= 0 {
					return fmt.Errorf("--%s must be greater than 0", flag)
				}
				minimum[key] = value
			}
			if cmd.Flags().Changed("gpu-model") {
				model, _ := cmd.Flags().GetString("gpu-model")
				if model != "" {
					minimum["gpuModel"] = model
				}
			}
			return sendJSON(cmd, "PATCH", "provisioning/templates/"+args[0], nil, map[string]any{"minimumHardware": minimum})
		},
	}
	set.Flags().Int("cpu-cores", 0, "minimum CPU cores")
	set.Flags().Int("memory-mib", 0, "minimum memory in MiB")
	set.Flags().Int("storage-gb", 0, "minimum storage in GB")
	set.Flags().String("gpu-model", "", "GPU model, matched within the compute GPU model name (for example MI300X)")
	set.Flags().Int("gpu-count", 0, "minimum compute GPUs")
	clearFloor := &cobra.Command{
		Use:   "clear <templateId>",
		Short: "Remove the floor",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			minimum := map[string]any{"cpuCores": nil, "memoryMiB": nil, "storageGB": nil, "gpuModel": nil, "gpuCount": nil}
			return sendJSON(cmd, "PATCH", "provisioning/templates/"+args[0], nil, map[string]any{"minimumHardware": minimum})
		},
	}
	cmd.AddCommand(set, clearFloor)
	return cmd
}

func provisioningTemplateUserDataCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user-data",
		Short: "Set or clear a template's write-only cloud-init user-data",
	}

	set := &cobra.Command{
		Use:   "set <templateId>",
		Short: "Set the user-data from a raw file (--from) or JSON/YAML body (--file)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := userDataBody(cmd)
			if err != nil {
				return err
			}
			return sendNoContent(cmd, "PUT", fmt.Sprintf("provisioning/templates/%s/user-data", args[0]), nil, body)
		},
	}
	addFileFlag(set, "JSON/YAML body carrying userData")
	set.Flags().String("from", "", "path to a raw cloud-init file to send as userData")
	cmd.AddCommand(set)

	cmd.AddCommand(&cobra.Command{
		Use:   "clear <templateId>",
		Short: "Clear the sealed user-data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendNoContent(cmd, "DELETE", fmt.Sprintf("provisioning/templates/%s/user-data", args[0]), nil, nil)
		},
	})
	return cmd
}

// userDataBody builds the PUT user-data payload. --from reads a raw cloud-init
// file into {"userData": ...}; otherwise --file supplies the JSON/YAML body
// directly. Exactly one source is required.
func userDataBody(cmd *cobra.Command) (any, error) {
	from, _ := cmd.Flags().GetString("from")
	if from != "" {
		data, err := readFileOrStdin(from)
		if err != nil {
			return nil, err
		}
		return map[string]string{"userData": string(data)}, nil
	}
	return requireBodyFile(cmd)
}

// -------- Server Tags --------

func provisioningTagsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tags",
		Short: "List a Site's tags, edit Server tags, and delete or rename a tag",
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List the tags known for a Site",
		RunE: func(cmd *cobra.Command, _ []string) error {
			site, _ := cmd.Flags().GetString("site-id")
			effective := defaultSite(site)
			if effective == "" {
				return fmt.Errorf("a Site is required: pass --site-id or the global --site")
			}
			q := newQuery().set("siteId", effective).build()
			return getJSON(cmd, "provisioning/tags", q)
		},
	}
	list.Flags().String("site-id", "", "the Site whose tag catalog to list (defaults to the global --site)")
	cmd.AddCommand(list)

	edit := &cobra.Command{
		Use:   "edit",
		Short: "Apply a tri-state tag edit to one or more Servers",
		Long:  "Edit Server tags via a JSON/YAML body, or with --server (repeatable), --add, and --remove.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, ok, err := readBodyFile(cmd)
			if err != nil {
				return err
			}
			if !ok {
				body, err = tagsEditBodyFromFlags(cmd)
				if err != nil {
					return err
				}
			}
			return sendJSON(cmd, "POST", "provisioning/tags", nil, body)
		},
	}
	addFileFlag(edit, "tag edit body ({serverIds, add, remove}); omit to use the flags below")
	edit.Flags().StringSlice("server", nil, "target Server id (repeatable)")
	edit.Flags().StringSlice("add", nil, "tag to add to every listed Server (repeatable)")
	edit.Flags().StringSlice("remove", nil, "tag to remove from every listed Server (repeatable)")
	cmd.AddCommand(edit)

	del := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a tag from a Site, its provisioner, and every Server that carries it",
		Long: "Delete a tag across a Site (server-tags.md). A manual tag leaves every Server spec that " +
			"names it, then the provisioner; an automatic tag is deleted from the provisioner only, " +
			"which may apply it again. Prints the Servers whose spec changed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q, err := tagSiteQuery(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "DELETE", "provisioning/tags/"+url.PathEscape(args[0]), q, nil)
		},
	}
	del.Flags().String("site-id", "", "the Site whose tag to delete (defaults to the global --site)")
	cmd.AddCommand(del)

	rename := &cobra.Command{
		Use:   "rename <name> <new-name>",
		Short: "Rename a manual tag across a Site, merging it into an existing tag of the new name",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q, err := tagSiteQuery(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "PATCH", "provisioning/tags/"+url.PathEscape(args[0]), q, map[string]any{"name": args[1]})
		},
	}
	rename.Flags().String("site-id", "", "the Site whose tag to rename (defaults to the global --site)")
	cmd.AddCommand(rename)
	return cmd
}

// tagSiteQuery is the siteId query every Site-scoped tag route requires, from --site-id or the
// global --site; without either it fails before any request, as the API would refuse it.
func tagSiteQuery(cmd *cobra.Command) (url.Values, error) {
	site, _ := cmd.Flags().GetString("site-id")
	effective := defaultSite(site)
	if effective == "" {
		return nil, fmt.Errorf("a Site is required: pass --site-id or the global --site")
	}
	return newQuery().set("siteId", effective).build(), nil
}

func tagsEditBodyFromFlags(cmd *cobra.Command) (map[string]any, error) {
	servers, _ := cmd.Flags().GetStringSlice("server")
	add, _ := cmd.Flags().GetStringSlice("add")
	remove, _ := cmd.Flags().GetStringSlice("remove")
	if len(servers) == 0 {
		return nil, fmt.Errorf("no target Servers: pass --server (repeatable) or --file")
	}
	if len(add) == 0 && len(remove) == 0 {
		return nil, fmt.Errorf("nothing to change: pass at least one --add or --remove")
	}
	body := map[string]any{"serverIds": servers}
	if len(add) > 0 {
		body["add"] = add
	}
	if len(remove) > 0 {
		body["remove"] = remove
	}
	return body, nil
}

// -------- Deploy / Release / Recover operations --------

func provisioningPreflightCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "preflight",
		Short: "Run deployment target preflight for one or more Servers",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := serverIdsBody(cmd, nil)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "POST", "provisioning/deployments/preflight", nil, body)
		},
	}
	addFileFlag(cmd, "preflight body ({serverIds}); omit to use --server")
	cmd.Flags().StringSlice("server", nil, "target Server id (repeatable)")
	return cmd
}

func provisioningDeployCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Create a durable OS deployment Operation",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "POST", "provisioning/deployment-operations", nil, body)
		},
	}
	addFileFlag(cmd, "deployment body (serverIds, templateId/settings, userData, network)")
	return cmd
}

func provisioningReleaseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "release",
		Short: "Create a durable release Operation",
		Long: "Create a durable release Operation. A Server a Platform claims (its platformClaim) is\n" +
			"refused with a conflict, even with --cancel-active-workflows: release a Platform's Servers\n" +
			"through `platforms delete <platformId> --release-servers` instead.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			extra := map[string]any{}
			collectEraseFlags(cmd, extra)
			body, err := serverIdsBody(cmd, extra)
			if err != nil {
				return err
			}
			if body, err = withCancelActiveWorkflows(cmd, body); err != nil {
				return err
			}
			err = sendJSON(cmd, "POST", "provisioning/release-operations", nil, body)
			return hintPlatformClaim(cmd, hintCancelActiveWorkflows(cmd, err, ""), bodyServerIDs(body), releaseThroughUninstall)
		},
	}
	addFileFlag(cmd, "release body ({serverIds, erase, ...}); omit to use the flags below")
	cmd.Flags().StringSlice("server", nil, "target Server id (repeatable)")
	addCancelActiveWorkflowsFlag(cmd)
	addEraseFlags(cmd)
	cmd.Flags().String("comment", "", "optional comment")
	cmd.Flags().Bool("unbind-static-ips", false, "unbind captured static IPs after release")
	return cmd
}

func provisioningRecoverCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recover",
		Short: "Create a durable recover (Return to Ready) Operation",
		Long: "Create a durable recover (Return to Ready) Operation. Recovering a deployed Server a\n" +
			"Platform claims is refused with a conflict, because it would release the Server; release a\n" +
			"Platform's Servers through `platforms delete <platformId> --release-servers` instead. A\n" +
			"claimed Server that is not deployed (for example a failed one) can still be recovered.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			extra := map[string]any{}
			if cmd.Flags().Changed("comment") {
				v, _ := cmd.Flags().GetString("comment")
				extra["comment"] = v
			}
			if cmd.Flags().Changed("unbind-static-ips") {
				v, _ := cmd.Flags().GetBool("unbind-static-ips")
				extra["unbindStaticIPs"] = v
			}
			body, err := serverIdsBody(cmd, extra)
			if err != nil {
				return err
			}
			if body, err = withCancelActiveWorkflows(cmd, body); err != nil {
				return err
			}
			err = sendJSON(cmd, "POST", "provisioning/recover-operations", nil, body)
			return hintPlatformClaim(cmd, hintCancelActiveWorkflows(cmd, err, ""), bodyServerIDs(body), releaseThroughUninstall)
		},
	}
	addFileFlag(cmd, "recover body ({serverIds, ...}); omit to use the flags below")
	cmd.Flags().StringSlice("server", nil, "target Server id (repeatable)")
	addCancelActiveWorkflowsFlag(cmd)
	cmd.Flags().String("comment", "", "optional comment")
	cmd.Flags().Bool("unbind-static-ips", false, "unbind captured static IPs during recovery")
	return cmd
}

func provisioningVerifyImageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "verify-image",
		Short: "Launch a custom-image verification Operation",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := requireBodyFile(cmd)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "POST", "provisioning/image-verifications", nil, body)
		},
	}
	addFileFlag(cmd, "verification body (integrationId, imageId, architecture, deployTarget, serverId, keepServer)")
	return cmd
}

func provisioningNetworksCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "networks",
		Short: "Inspect live Server network configuration",
	}
	inspect := &cobra.Command{
		Use:   "inspect",
		Short: "Inspect the live network of one or more Servers",
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := serverIdsBody(cmd, nil)
			if err != nil {
				return err
			}
			return sendJSON(cmd, "POST", "provisioning/networks/inspect", nil, body)
		},
	}
	addFileFlag(inspect, "inspection body ({serverIds}); omit to use --server")
	inspect.Flags().StringSlice("server", nil, "target Server id (repeatable)")
	cmd.AddCommand(inspect)
	return cmd
}

func provisioningTasksCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "Inspect and retry provisioning tasks",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "get <taskId>",
		Short: "Get one provisioning task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return getJSON(cmd, "provisioning/tasks/"+args[0], nil)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "retry <taskId>",
		Short: "Retry a retryable provisioning task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendJSON(cmd, "POST", fmt.Sprintf("provisioning/tasks/%s/retry", args[0]), nil, nil)
		},
	})
	return cmd
}

// -------- shared body builders --------

// serverIdsBody builds a request body for the batch endpoints that take a
// serverIds list. A --file body wins when provided; otherwise the --server flag
// values form the list and extra fields (for example erase controls) are merged
// in. It errors when neither a file nor any --server is given.
func serverIdsBody(cmd *cobra.Command, extra map[string]any) (any, error) {
	if body, ok, err := readBodyFile(cmd); err != nil {
		return nil, err
	} else if ok {
		return body, nil
	}
	servers, _ := cmd.Flags().GetStringSlice("server")
	if len(servers) == 0 {
		return nil, fmt.Errorf("no target Servers: pass --server (repeatable) or --file")
	}
	body := map[string]any{"serverIds": servers}
	for k, v := range extra {
		body[k] = v
	}
	return body, nil
}

// addEraseFlags registers the disk-erase controls shared by release.
func addEraseFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("erase", false, "wipe disks on release")
	cmd.Flags().Bool("secure-erase", false, "request hardware secure erase (requires --erase)")
	cmd.Flags().Bool("quick-erase", false, "request quick erase (requires --erase)")
}

// collectEraseFlags copies explicitly-set release controls into the extra map so
// an unset flag is omitted rather than sent as a default the server would honor.
func collectEraseFlags(cmd *cobra.Command, extra map[string]any) {
	for flag, field := range map[string]string{
		"erase":             "erase",
		"secure-erase":      "secureErase",
		"quick-erase":       "quickErase",
		"unbind-static-ips": "unbindStaticIPs",
	} {
		if cmd.Flags().Changed(flag) {
			v, _ := cmd.Flags().GetBool(flag)
			extra[field] = v
		}
	}
	if cmd.Flags().Changed("comment") {
		v, _ := cmd.Flags().GetString("comment")
		extra["comment"] = v
	}
}

// fileSizeAndSHA256 reads f once to compute the size and lowercase hex SHA-256
// the upload intent declares, then rewinds it so the same bytes stream as the
// content. An empty file is refused here, since the contract requires a positive
// size and an empty image can never be deployed.
func fileSizeAndSHA256(f *os.File) (int64, string, error) {
	sum := sha256.New()
	size, err := io.Copy(sum, f)
	if err != nil {
		return 0, "", fmt.Errorf("read image file: %w", err)
	}
	if size == 0 {
		return 0, "", fmt.Errorf("image file %s is empty", f.Name())
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, "", fmt.Errorf("rewind image file: %w", err)
	}
	return size, hex.EncodeToString(sum.Sum(nil)), nil
}
