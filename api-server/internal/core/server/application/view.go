package application

import (
	"github.com/maple52046/swallow/internal/core/convergence"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/shared/wire"
)

// ServerItem is the API representation of a Server as a migrated resource (decision 071): its
// identity and origin, its spec generation, the spec (the desired provisioner-realized fields), and
// the status (everything observed, derived, or written by its controller).
type ServerItem struct {
	ID         string           `json:"id"`
	Origin     string           `json:"origin"`
	Generation int64            `json:"generation"`
	Spec       ServerSpecItem   `json:"spec"`
	Status     ServerStatusItem `json:"status"`
}

// ServerSpecItem is the published Server spec. Tags is the complete set of manual tags the Server
// must carry (server-tags.md); ZoneID and PoolID are its placement (infrastructure.md), ZoneID null
// for the provisioner's default zone and PoolID null for no Pool.
type ServerSpecItem struct {
	Tags   []string `json:"tags"`
	ZoneID *string  `json:"zoneId"`
	PoolID *string  `json:"poolId"`
}

// ServerStatusItem is the published Server status.
//
// Optional fields are pointers so that "not observed" serializes as null. That
// distinction is load-bearing here: a server with no hostname is normal before
// commissioning, and an axis that is null has never been observed rather than being
// in some default state.
type ServerStatusItem struct {
	// ObservedGeneration is the spec generation the conditions were judged for.
	ObservedGeneration int64                       `json:"observedGeneration"`
	Conditions         []convergence.ConditionItem `json:"conditions"`

	Source ServerSourceItem `json:"source"`

	Hostname             *string         `json:"hostname"`
	FQDN                 *string         `json:"fqdn"`
	Addresses            []string        `json:"addresses"`
	Architecture         string          `json:"architecture"`
	CPUCores             int             `json:"cpuCores"`
	CPUModel             string          `json:"cpuModel"`
	MemoryMiB            int64           `json:"memoryMiB"`
	StorageGB            float64         `json:"storageGB"`
	GPUs                 []ServerGPUItem `json:"gpus"`
	SystemVendor         string          `json:"systemVendor"`
	SystemProduct        string          `json:"systemProduct"`
	ProviderZone         string          `json:"providerZone"`
	ProviderResourcePool string          `json:"providerResourcePool"`
	ProviderPod          string          `json:"providerPod"`
	// Tags are every tag the provisioner reports; AutomaticTags is the provider-computed subset,
	// which the spec never owns.
	Tags          []string `json:"tags"`
	AutomaticTags []string `json:"automaticTags"`

	Hardware ServerHardwareItem `json:"hardware"`

	Deployment   *DeploymentAxisItem   `json:"deployment"`
	Provisioning *ProvisioningAxisItem `json:"provisioning"`
	Membership   *MembershipAxisItem   `json:"membership"`
	// Health is always set by the list and detail reads, which classify it (servers-list.md,
	// Health); it is null only in a stream event, which does not (servers-stream.md).
	Health *HealthAxisItem `json:"health"`

	// PlatformClaim is the Platform whose accepted deployment targets this Server (decision 067),
	// null when none does. It is swallow-owned intent, unlike the observed membership axis, and it
	// is why a claimed Server cannot be released directly.
	PlatformClaim *PlatformClaimItem `json:"platformClaim"`

	// DefaultUser is the effective Server Default User (decision 039), omitted when unknown. It is
	// what automation logs in as, so a client showing an SSH login or a docker-group account must
	// read this rather than provisioning.deployedImageDefaultUser.
	DefaultUser *DefaultUserItem `json:"defaultUser,omitempty"`

	Absent     bool    `json:"absent"`
	LastSeenAt *string `json:"lastSeenAt"`

	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type ServerSourceItem struct {
	SiteID            string `json:"siteId"`
	IntegrationID     string `json:"integrationId"`
	ProviderMachineID string `json:"providerMachineId"`
}

type ServerHardwareItem struct {
	SystemUUID   *string  `json:"systemUuid"`
	SerialNumber *string  `json:"serialNumber"`
	MACAddresses []string `json:"macAddresses"`
}

// ServerGPUItem is one grouped GPU Inventory item. Kind is always populated, including when the
// stored Server predates classification, so API consumers never need vendor heuristics.
type ServerGPUItem struct {
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	Count  int    `json:"count"`
	Kind   string `json:"kind"`
}

type DeploymentAxisItem struct {
	State       string `json:"state"`
	OperationID string `json:"operationId"`
	StepID      string `json:"stepId"`
	Attempt     int    `json:"attempt"`
	// Code is the failed Step's stable error code, so a client can render a concise root
	// cause without parsing StatusReason. Empty for a non-failed deployment.
	Code         string  `json:"code"`
	Stage        string  `json:"stage"`
	StatusReason string  `json:"statusReason"`
	StartedAt    string  `json:"startedAt"`
	FinishedAt   *string `json:"finishedAt"`
	UpdatedAt    string  `json:"updatedAt"`
}

type ProvisioningAxisItem struct {
	// State is the swallow-defined OS Provisioning State (servers-list.md, decision 048) that
	// clients branch on; ProviderState is the provider's own label and is display only.
	State string `json:"state"`
	// StateSince is when swallow first observed State, omitted when unknown (servers-list.md).
	StateSince    *string `json:"stateSince,omitempty"`
	ProviderState string  `json:"providerState"`
	// ErrorDescription is the provisioner's own machine-level failure reason, present only for
	// failure states and omitted otherwise. Display and diagnostics only; it lets a client show
	// why a lifecycle action failed (e.g. "Failed to erase disks.") without a separate event read.
	ErrorDescription string `json:"errorDescription,omitempty"`
	PowerState       string `json:"powerState"`
	// PowerControl is what the power driver lets the provisioner do (none, manual, automatic),
	// so a client can tell "no driver" from "driver set but power unreadable" without the live
	// Power Configuration read (servers-list.md). Omitted until it has been observed.
	PowerControl string `json:"powerControl,omitempty"`
	OSSystem     string `json:"osSystem"`
	DistroSeries string `json:"distroSeries"`
	// DeployedImageName is the effective display name of the deployed OS image (provider
	// catalog name overlaid with any swallow custom name), mirrored during reconcile. Empty
	// when nothing is deployed or the image could not be resolved from the catalog.
	DeployedImageName string `json:"deployedImageName"`
	// DeployedImageDefaultUser is the deployed image's effective default login user, the account
	// swallow automation logs in as (decision 039). Omitted when unknown.
	DeployedImageDefaultUser string `json:"deployedImageDefaultUser,omitempty"`
	// Ephemeral means the deployed OS runs from memory: anything written to it is
	// lost on reboot. Clients must show it, because no other field distinguishes such
	// a machine from one with the same OS installed on disk.
	Ephemeral bool   `json:"ephemeral"`
	HWEKernel string `json:"hweKernel"`
	Locked    bool   `json:"locked"`
	// InspectionRequired means the provisioner's storage layout cannot take a disk deployment
	// until the Server is inspected again (servers-list.md); disk deployments are refused while
	// it is set. InspectionRequiredReason is the user-facing explanation. Both are omitted
	// when not required.
	InspectionRequired       bool   `json:"inspectionRequired,omitempty"`
	InspectionRequiredReason string `json:"inspectionRequiredReason,omitempty"`
	CommissioningStatus      string `json:"commissioningStatus"`
	TestingStatus            string `json:"testingStatus"`
	IntegrationID            string `json:"integrationId"`
	ObservedAt               string `json:"observedAt"`
}

type MembershipAxisItem struct {
	PlatformID string `json:"platformId"`
	NodeName   string `json:"nodeName"`
	Role       string `json:"role"`
	State      string `json:"state"`
	// Conditions is always an array, empty when the platform reports none.
	Conditions []MembershipConditionItem `json:"conditions"`
	ObservedAt string                    `json:"observedAt"`
}

// MembershipConditionItem is the published shape of a condition the platform reports on a member
// node (servers-list.md, membership.conditions).
type MembershipConditionItem struct {
	Type               string  `json:"type"`
	Status             string  `json:"status"`
	Reason             string  `json:"reason"`
	Message            string  `json:"message"`
	LastTransitionTime *string `json:"lastTransitionTime"`
}

// HealthAxisItem is the published health axis (servers-list.md, Health): State is one of the
// serverdomain.Health* values, and ObservedAt is the time of the metrics sample behind up or down,
// null for unknown and not_applicable.
type HealthAxisItem struct {
	State      string  `json:"state"`
	ObservedAt *string `json:"observedAt"`
}

// PlatformClaimItem is the published shape of a Platform Claim: the claiming Platform and when
// its deployment was accepted. The Platform's name is not included; clients resolve it.
type PlatformClaimItem struct {
	PlatformID string `json:"platformId"`
	ClaimedAt  string `json:"claimedAt"`
}

// DefaultUserItem is the published shape of the effective Server Default User: the account and
// whether it was set on the Server (`server`) or comes from the deployed OS Image (`os_image`).
type DefaultUserItem struct {
	User   string `json:"user"`
	Source string `json:"source"`
}

// ToDefaultUserItem maps the Server's effective default user, or nil when none is known.
func ToDefaultUserItem(s *serverdomain.Server) *DefaultUserItem {
	user, source := s.EffectiveDefaultUser()
	if user == "" {
		return nil
	}
	return &DefaultUserItem{User: user, Source: string(source)}
}

// ToServerItem maps a Server onto its API shape.
func ToServerItem(s *serverdomain.Server) ServerItem {
	return ServerItem{
		ID:         s.ID,
		Origin:     string(s.Origin),
		Generation: s.Generation,
		Spec:       ServerSpecItem{Tags: wire.Strings(s.Spec.Tags), ZoneID: optionalID(s.Spec.ZoneID), PoolID: optionalID(s.Spec.PoolID)},
		Status:     toServerStatusItem(s),
	}
}

func toServerStatusItem(s *serverdomain.Server) ServerStatusItem {
	item := ServerStatusItem{
		ObservedGeneration: s.Convergence.ObservedGeneration,
		Conditions:         convergence.ConditionItems(s.Convergence.Conditions),
		Source: ServerSourceItem{
			SiteID:            s.Source.SiteID,
			IntegrationID:     s.Source.IntegrationID,
			ProviderMachineID: s.Source.ProviderMachineID,
		},
		Hostname:             wire.String(s.Observed.Hostname),
		FQDN:                 wire.String(s.Observed.FQDN),
		Addresses:            wire.Strings(s.Observed.Addresses),
		Architecture:         s.Observed.Architecture,
		CPUCores:             s.Observed.CPUCores,
		CPUModel:             s.Observed.CPUModel,
		MemoryMiB:            s.Observed.MemoryMiB,
		StorageGB:            s.Observed.StorageGB,
		GPUs:                 make([]ServerGPUItem, 0, len(s.Observed.GPUs)),
		SystemVendor:         s.Observed.SystemVendor,
		SystemProduct:        s.Observed.SystemProduct,
		ProviderZone:         s.Observed.ProviderZone,
		ProviderResourcePool: s.Observed.ProviderResourcePool,
		ProviderPod:          s.Observed.ProviderPod,
		Tags:                 wire.Strings(s.Observed.Tags),
		AutomaticTags:        wire.Strings(s.Observed.AutomaticTags),
		Hardware: ServerHardwareItem{
			SystemUUID:   wire.String(s.Hardware.SystemUUID),
			SerialNumber: wire.String(s.Hardware.SerialNumber),
			MACAddresses: wire.Strings(s.Hardware.MACAddresses),
		},
		DefaultUser: ToDefaultUserItem(s),
		Absent:      s.Absent,
		LastSeenAt:  wire.TimePtr(s.LastSeenAt),
		CreatedAt:   wire.Time(s.CreatedAt),
		UpdatedAt:   wire.Time(s.UpdatedAt),
	}

	for _, gpu := range s.Observed.GPUs {
		item.GPUs = append(item.GPUs, ServerGPUItem{
			Vendor: gpu.Vendor,
			Model:  gpu.Model,
			Count:  gpu.Count,
			Kind:   string(gpu.ClassifiedKind()),
		})
	}

	if d := s.Deployment; d != nil {
		var finishedAt *string
		if d.FinishedAt != nil {
			finishedAt = wire.TimePtr(*d.FinishedAt)
		}
		item.Deployment = &DeploymentAxisItem{
			State:        string(d.State),
			OperationID:  d.OperationID,
			StepID:       d.StepID,
			Attempt:      d.Attempt,
			Code:         d.Code,
			Stage:        d.Stage,
			StatusReason: d.StatusReason,
			StartedAt:    wire.Time(d.StartedAt),
			FinishedAt:   finishedAt,
			UpdatedAt:    wire.Time(d.UpdatedAt),
		}
	}

	if p := s.Provisioning; p != nil {
		item.Provisioning = &ProvisioningAxisItem{
			State:                    p.State,
			StateSince:               wire.TimePtr(p.StateSince),
			ProviderState:            p.ProviderState,
			ErrorDescription:         p.ErrorDescription,
			PowerState:               p.PowerState,
			PowerControl:             p.PowerControl,
			OSSystem:                 p.OSSystem,
			DistroSeries:             p.DistroSeries,
			DeployedImageName:        p.DeployedImageName,
			DeployedImageDefaultUser: p.DeployedImageDefaultUser,
			Ephemeral:                p.Ephemeral,
			HWEKernel:                p.HWEKernel,
			Locked:                   p.Locked,
			InspectionRequired:       p.InspectionRequired,
			InspectionRequiredReason: p.InspectionRequiredReason,
			CommissioningStatus:      p.CommissioningStatus,
			TestingStatus:            p.TestingStatus,
			IntegrationID:            p.IntegrationID,
			ObservedAt:               wire.Time(p.ObservedAt),
		}
	}

	if m := s.Membership; m != nil {
		item.Membership = &MembershipAxisItem{
			PlatformID: m.PlatformID,
			NodeName:   m.NodeName,
			Role:       m.Role,
			State:      m.State,
			Conditions: make([]MembershipConditionItem, 0, len(m.Conditions)),
			ObservedAt: wire.Time(m.ObservedAt),
		}
		for _, c := range m.Conditions {
			condition := MembershipConditionItem{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: c.Message}
			if c.LastTransitionTime != nil {
				at := wire.Time(*c.LastTransitionTime)
				condition.LastTransitionTime = &at
			}
			item.Membership.Conditions = append(item.Membership.Conditions, condition)
		}
	}

	if h := s.Health; h != nil {
		item.Health = &HealthAxisItem{
			State:      h.State,
			ObservedAt: wire.OptionalTime(h.ObservedAt),
		}
	}

	if c := s.PlatformClaim; c != nil {
		item.PlatformClaim = &PlatformClaimItem{PlatformID: c.PlatformID, ClaimedAt: wire.Time(c.ClaimedAt)}
	}

	return item
}

func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}
