import type {
  OSImageUploadProgress,
  ProvisioningRepository,
  UploadOSImageInput,
} from "@/application/ports/ProvisioningRepository";
import type {
  BootISO,
  BootISOCatalog,
  BootISOMount,
  CreateBootISOInput,
  MountBootISOInput,
  CreateDeploymentTemplateInput,
  CreateImageVerificationInput,
  DeploymentTemplate,
  DeploymentTargetPreflightResult,
  DeployServersInput,
  EditServerTagsInput,
  HostEnrollmentBundle,
  ProvisionerHttpProxy,
  ProvisionerSubnet,
  ProvisioningOperationReference,
  RecoverServersOperationInput,
  ReleaseServersOperationInput,
  NetworkInspectionResult,
  ServerTagOption,
  ServerTagsResult,
  SetProvisionerHttpProxyInput,
  UpdateDeploymentTemplateInput,
  VirtualMachineEnrollmentAccepted,
  VirtualMachineEnrollmentInput,
} from "@/domain/provisioning/types";
import type { OSImage, OSImageMetadata, ProvisionerImageCatalog } from "@/domain/site/types";
import { ApiRequestError, apiRequest, apiUpload } from "./client";
import type { JsonRequestBody, JsonResponse } from "./contractTypes";
import { sha256OfFile } from "./fileDigest";
import type { operations } from "./generated/openapi";

/**
 * HTTP adapter for the active provider-owned provisioning contract.
 *
 * It sends cloud-init only on write calls and never caches it. A completed target
 * preflight remains a domain result even when it reports blocking issues.
 */
export class ApiProvisioningRepository implements ProvisioningRepository {
  async listTemplates(filters?: {
    siteId?: string;
    integrationId?: string;
  }): Promise<DeploymentTemplate[]> {
    const query = new URLSearchParams();
    if (filters?.siteId) query.set("siteId", filters.siteId);
    if (filters?.integrationId)
      query.set("integrationId", filters.integrationId);
    const suffix = query.toString() ? `?${query}` : "";
    return apiRequest<DeploymentTemplate[]>(
      `/api/v1/provisioning/templates${suffix}`,
    );
  }

  async getTemplate(id: string): Promise<DeploymentTemplate | null> {
    try {
      return await apiRequest<DeploymentTemplate>(
        `/api/v1/provisioning/templates/${encodeURIComponent(id)}`,
      );
    } catch (error) {
      if (error instanceof ApiRequestError && error.status === 404) return null;
      throw error;
    }
  }

  async createTemplate(
    input: CreateDeploymentTemplateInput,
  ): Promise<DeploymentTemplate> {
    return apiRequest<DeploymentTemplate>("/api/v1/provisioning/templates", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  async updateTemplate(
    id: string,
    input: UpdateDeploymentTemplateInput,
  ): Promise<DeploymentTemplate> {
    return apiRequest<DeploymentTemplate>(
      `/api/v1/provisioning/templates/${encodeURIComponent(id)}`,
      { method: "PATCH", body: JSON.stringify(input) },
    );
  }

  async deleteTemplate(id: string): Promise<void> {
    await apiRequest<void>(
      `/api/v1/provisioning/templates/${encodeURIComponent(id)}`,
      {
        method: "DELETE",
      },
    );
  }

  async replaceTemplateUserData(id: string, userData: string): Promise<void> {
    await apiRequest<void>(
      `/api/v1/provisioning/templates/${encodeURIComponent(id)}/user-data`,
      { method: "PUT", body: JSON.stringify({ userData }) },
    );
  }

  async clearTemplateUserData(id: string): Promise<void> {
    await apiRequest<void>(
      `/api/v1/provisioning/templates/${encodeURIComponent(id)}/user-data`,
      { method: "DELETE" },
    );
  }

  async preflightDeploymentTargets(
    serverIds: string[],
  ): Promise<DeploymentTargetPreflightResult> {
    return apiRequest<DeploymentTargetPreflightResult>(
      "/api/v1/provisioning/deployments/preflight",
      {
        method: "POST",
        body: JSON.stringify({ serverIds }),
      },
    );
  }

  async inspectDeploymentNetworks(
    serverIds: string[],
  ): Promise<NetworkInspectionResult> {
    return apiRequest<NetworkInspectionResult>(
      "/api/v1/provisioning/networks/inspect",
      {
        method: "POST",
        body: JSON.stringify({ serverIds }),
      },
    );
  }

  async createDeploymentOperation(
    input: DeployServersInput,
  ): Promise<ProvisioningOperationReference> {
    return apiRequest<ProvisioningOperationReference>(
      "/api/v1/provisioning/deployment-operations",
      { method: "POST", body: JSON.stringify(input) },
    );
  }

  async createReleaseOperation(
    input: ReleaseServersOperationInput,
  ): Promise<ProvisioningOperationReference> {
    return apiRequest<ProvisioningOperationReference>(
      "/api/v1/provisioning/release-operations",
      { method: "POST", body: JSON.stringify(input) },
    );
  }

  async createRecoverOperation(
    input: RecoverServersOperationInput,
  ): Promise<ProvisioningOperationReference> {
    return apiRequest<ProvisioningOperationReference>(
      "/api/v1/provisioning/recover-operations",
      { method: "POST", body: JSON.stringify(input) },
    );
  }

  async createImageVerification(
    input: CreateImageVerificationInput,
  ): Promise<ProvisioningOperationReference> {
    return apiRequest<ProvisioningOperationReference>(
      "/api/v1/provisioning/image-verifications",
      { method: "POST", body: JSON.stringify(input) },
    );
  }

  async listOSImages(integrationId: string): Promise<OSImage[]> {
    const query = new URLSearchParams({ integrationId });
    return apiRequest<OSImage[]>(`/api/v1/provisioning/images?${query}`);
  }

  /** `GET /image-catalogs` (provisioning.md "Image catalogs of a Site"), unwrapped from `items`. */
  async listOSImageCatalogs(siteId?: string): Promise<ProvisionerImageCatalog[]> {
    const query = siteId ? `?${new URLSearchParams({ siteId })}` : "";
    const response = await apiRequest<JsonResponse<operations["listOsImageCatalogs"], 200>>(
      `/api/v1/provisioning/image-catalogs${query}`,
    );
    return response.items;
  }

  /**
   * Runs the contract's two-step OS image upload (provisioning.md, OS Image Upload): hashes the
   * file in the browser, records the intent with its size and SHA-256 at
   * `POST /image-uploads`, then streams the raw file to `PUT /image-uploads/{id}/content`, whose
   * 201 body is the created catalog row. An upload is single-use, so a failed content request is
   * not retried here; the user starts over and a new upload is recorded. Optional fields are
   * omitted rather than sent blank so the backend applies provider defaults.
   */
  async uploadOSImage(
    integrationId: string,
    input: UploadOSImageInput,
    onProgress?: (progress: OSImageUploadProgress) => void,
  ): Promise<OSImage> {
    const total = input.file.size;
    const sha256 = await sha256OfFile(input.file, (loaded) =>
      onProgress?.({ phase: "hashing", loaded, total }),
    );
    const intent: JsonRequestBody<operations["createOsImageUpload"]> = {
      integrationId,
      name: input.name,
      architecture: input.architecture,
      sizeBytes: total,
      sha256,
      ...(input.title ? { title: input.title } : {}),
      ...(input.filetype ? { filetype: input.filetype } : {}),
      ...(input.baseImage ? { baseImage: input.baseImage } : {}),
      ...(input.defaultUser ? { defaultUser: input.defaultUser } : {}),
    };
    const upload = await apiRequest<
      JsonResponse<operations["createOsImageUpload"], 201>
    >("/api/v1/provisioning/image-uploads", {
      method: "POST",
      body: JSON.stringify(intent),
    });
    // The browser's first upload progress event can come late (or, for a small file, only at
    // the end), so the phase change is reported as soon as the content request starts.
    onProgress?.({ phase: "uploading", loaded: 0, total });
    return apiUpload<OSImage>(
      `/api/v1/provisioning/image-uploads/${encodeURIComponent(upload.id)}/content`,
      input.file,
      {
        method: "PUT",
        contentType: "application/octet-stream",
        onProgress: (progress) => onProgress?.({ phase: "uploading", ...progress }),
      },
    );
  }

  async deleteOSImage(
    integrationId: string,
    imageId: string,
    architecture: string,
  ): Promise<void> {
    const query = new URLSearchParams({ integrationId, imageId, architecture });
    await apiRequest<void>(`/api/v1/provisioning/images?${query}`, {
      method: "DELETE",
    });
  }

  async setOSImageMetadata(
    integrationId: string,
    imageId: string,
    architecture: string,
    metadata: OSImageMetadata,
  ): Promise<void> {
    const query = new URLSearchParams({ integrationId, imageId, architecture });
    await apiRequest<void>(`/api/v1/provisioning/images/metadata?${query}`, {
      method: "PUT",
      body: JSON.stringify(metadata),
    });
  }

  async clearOSImageMetadata(
    integrationId: string,
    imageId: string,
    architecture: string,
  ): Promise<void> {
    const query = new URLSearchParams({ integrationId, imageId, architecture });
    await apiRequest<void>(`/api/v1/provisioning/images/metadata?${query}`, {
      method: "DELETE",
    });
  }

  async listServerTags(siteId: string): Promise<ServerTagOption[]> {
    const query = new URLSearchParams({ siteId });
    // The endpoint wraps the list in a `tags` envelope; unwrap to the port's flat array.
    const response = await apiRequest<{ tags: ServerTagOption[] }>(
      `/api/v1/provisioning/tags?${query}`,
    );
    return response.tags ?? [];
  }

  async editServerTags(
    input: EditServerTagsInput,
  ): Promise<ServerTagsResult[]> {
    // The endpoint wraps the per-Server results in a `servers` envelope; unwrap to the port's array.
    const response = await apiRequest<{ servers: ServerTagsResult[] }>(
      "/api/v1/provisioning/tags",
      { method: "POST", body: JSON.stringify(input) },
    );
    return response.servers ?? [];
  }

  async deleteServerTag(
    siteId: string,
    name: string,
  ): Promise<ServerTagsResult[]> {
    const response = await apiRequest<
      JsonResponse<operations["deleteServerTag"], 200>
    >(this.serverTagPath(siteId, name), { method: "DELETE" });
    return response.servers;
  }

  async renameServerTag(
    siteId: string,
    name: string,
    newName: string,
  ): Promise<ServerTagsResult[]> {
    const body: JsonRequestBody<operations["renameServerTag"]> = {
      name: newName,
    };
    const response = await apiRequest<
      JsonResponse<operations["renameServerTag"], 200>
    >(this.serverTagPath(siteId, name), {
      method: "PATCH",
      body: JSON.stringify(body),
    });
    return response.servers;
  }

  /** The `/provisioning/tags/{name}` route of one Site's tag; the Site is a query parameter. */
  private serverTagPath(siteId: string, name: string): string {
    const query = new URLSearchParams({ siteId });
    return `/api/v1/provisioning/tags/${encodeURIComponent(name)}?${query}`;
  }

  async listBootISOs(filters?: {
    siteId?: string;
    integrationId?: string;
  }): Promise<BootISOCatalog> {
    const query = new URLSearchParams();
    if (filters?.siteId) query.set("siteId", filters.siteId);
    if (filters?.integrationId)
      query.set("integrationId", filters.integrationId);
    const suffix = query.toString() ? `?${query}` : "";
    // Never cached: `inUseBy` changes whenever a Server's Boot Media is enabled or switched.
    const response = await apiRequest<BootISOCatalog>(
      `/api/v1/provisioning/boot-isos${suffix}`,
      { cache: "no-store" },
    );
    return {
      builder: response.builder ?? { available: false },
      items: response.items ?? [],
    };
  }

  async createBootISO(input: CreateBootISOInput): Promise<BootISO> {
    return apiRequest<BootISO>("/api/v1/provisioning/boot-isos", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  async deleteBootISO(id: string): Promise<void> {
    await apiRequest<void>(
      `/api/v1/provisioning/boot-isos/${encodeURIComponent(id)}`,
      { method: "DELETE" },
    );
  }

  async rebuildBootISO(id: string): Promise<BootISO> {
    // The rebuild takes no body: the API re-renders from the ISO's own stored rack address.
    return apiRequest<BootISO>(
      `/api/v1/provisioning/boot-isos/${encodeURIComponent(id)}/rebuild`,
      { method: "POST" },
    );
  }

  async mountBootISO(isoId: string, input: MountBootISOInput): Promise<BootISOMount> {
    // The body carries a BMC password (contract boot-isos.md); it is sent and nothing here keeps or
    // logs it.
    return apiRequest<BootISOMount>(this.bootISOMountsPath(isoId), {
      method: "POST",
      cache: "no-store",
      body: JSON.stringify(input),
    });
  }

  async listBootISOMounts(isoId: string): Promise<BootISOMount[]> {
    const response = await apiRequest<{ items: BootISOMount[] }>(
      this.bootISOMountsPath(isoId),
      { cache: "no-store" },
    );
    return response.items;
  }

  /** The `/mounts` route of one Boot ISO. */
  private bootISOMountsPath(isoId: string): string {
    return `/api/v1/provisioning/boot-isos/${encodeURIComponent(isoId)}/mounts`;
  }

  async getHostEnrollmentBundle(
    integrationId: string,
    swallowUrl: string,
  ): Promise<HostEnrollmentBundle> {
    // The response carries the provisioner's credential (contract server-enrollment.md), so it is
    // fetched with no-store and returned straight to the caller; nothing here keeps or logs it.
    return apiRequest<HostEnrollmentBundle>(
      `/api/v1/provisioning/integrations/${encodeURIComponent(integrationId)}/enroll-bundle`,
      { method: "POST", cache: "no-store", body: JSON.stringify({ swallowUrl }) },
    );
  }

  async enrollVirtualMachines(
    input: VirtualMachineEnrollmentInput,
  ): Promise<VirtualMachineEnrollmentAccepted> {
    // Optional fields are sent only when chosen, so the contract's defaults (the Server Default
    // User, no Boot ISO, ask before stopping a running domain) apply otherwise.
    const body: VirtualMachineEnrollmentInput = {
      integrationId: input.integrationId,
      hypervisorServerId: input.hypervisorServerId,
      domains: input.domains,
    };
    if (input.bootIsoId) body.bootIsoId = input.bootIsoId;
    if (input.account?.trim()) body.account = input.account.trim();
    if (input.powerOffRunning) body.powerOffRunning = true;
    return apiRequest<VirtualMachineEnrollmentAccepted>(
      "/api/v1/provisioning/virtual-machine-enrollments",
      { method: "POST", body: JSON.stringify(body) },
    );
  }

  async getProvisionerHttpProxy(integrationId: string): Promise<ProvisionerHttpProxy> {
    // Live provisioner state a user is about to edit (contract provisioner-http-proxy.md), so
    // a cached copy must never stand in for it.
    return apiRequest<ProvisionerHttpProxy>(
      `/api/v1/provisioning/integrations/${encodeURIComponent(integrationId)}/http-proxy`,
      { cache: "no-store" },
    );
  }

  async setProvisionerHttpProxy(
    integrationId: string,
    input: SetProvisionerHttpProxyInput,
  ): Promise<ProvisionerHttpProxy> {
    // `httpProxy` is always sent: the contract requires it to be empty for `none` and `builtin`, and
    // the write replaces mode and URL together.
    return apiRequest<ProvisionerHttpProxy>(
      `/api/v1/provisioning/integrations/${encodeURIComponent(integrationId)}/http-proxy`,
      {
        method: "PUT",
        cache: "no-store",
        body: JSON.stringify({ mode: input.mode, httpProxy: input.httpProxy }),
      },
    );
  }

  async listProvisionerSubnets(integrationId: string): Promise<ProvisionerSubnet[]> {
    // Live provisioner state (contract provisioner-subnet-dns.md); the response wraps the list with
    // its integrationId, which the caller already knows, so only the subnets are returned.
    const response = await apiRequest<{ integrationId: string; subnets: ProvisionerSubnet[] }>(
      `/api/v1/provisioning/integrations/${encodeURIComponent(integrationId)}/subnets`,
      { cache: "no-store" },
    );
    return response.subnets;
  }

  async setProvisionerSubnetDnsServers(
    integrationId: string,
    subnetId: string,
    dnsServers: string[],
  ): Promise<ProvisionerSubnet> {
    // The field is always sent, `[]` included: the contract refuses a body without it so a client
    // cannot clear the setting by accident.
    return apiRequest<ProvisionerSubnet>(
      `/api/v1/provisioning/integrations/${encodeURIComponent(integrationId)}/subnets/${encodeURIComponent(subnetId)}/dns-servers`,
      {
        method: "PUT",
        cache: "no-store",
        body: JSON.stringify({ dnsServers }),
      },
    );
  }
}
