package maas

import (
	"encoding/json"
	"strconv"
	"strings"

	provisioningdomain "github.com/maple52046/swallow/internal/core/provisioning/domain"
)

// machineJSON is the subset of a MAAS machine object swallow reads. MAAS returns far
// more (block devices, NUMA topology, power parameters); anything not listed here is
// deliberately ignored.
type machineJSON struct {
	SystemID   string `json:"system_id"`
	Hostname   string `json:"hostname"`
	FQDN       string `json:"fqdn"`
	Status     int    `json:"status"`
	StatusName string `json:"status_name"`
	// ErrorDescription is MAAS's own machine-level failure reason (e.g. "Failed to erase
	// disks."), populated while the machine is in a failure state. It is the detail an
	// user needs to tell why a deploy or release failed and is otherwise buried only in
	// the provider event log; carried through so swallow can surface it on the failed state.
	ErrorDescription string  `json:"error_description"`
	Architecture     string  `json:"architecture"`
	CPUCount         int     `json:"cpu_count"`
	Memory           int64   `json:"memory"`
	Storage          float64 `json:"storage"`
	PowerState       string  `json:"power_state"`
	// PowerType is the machine's power driver, read only to classify its power control; the
	// driver's parameters are a separate admin-only call and are never read here.
	PowerType    string     `json:"power_type"`
	OSystem      string     `json:"osystem"`
	DistroSeries string     `json:"distro_series"`
	IPAddresses  []string   `json:"ip_addresses"`
	TagNames     []string   `json:"tag_names"`
	Zone         *namedJSON `json:"zone"`
	Pool         *namedJSON `json:"pool"`
	Pod          *namedJSON `json:"pod"`
	Locked       bool       `json:"locked"`

	CommissioningStatusName string `json:"commissioning_status_name"`
	TestingStatusName       string `json:"testing_status_name"`

	// EphemeralDeploy is a pointer so that "MAAS did not report this" stays
	// distinguishable from "MAAS reported false". The difference matters when
	// verifying that a requested ephemeral deployment was actually honoured: silence
	// from a version that predates the field is not evidence either way, whereas an
	// explicit false is evidence that the request was ignored.
	EphemeralDeploy *bool  `json:"ephemeral_deploy"`
	HWEKernel       string `json:"hwe_kernel"`

	// Hardware identity. MAAS populates these from DMI during commissioning, so an
	// uncommissioned machine reports none of them and older MAAS versions omit
	// hardware_uuid entirely. All three are therefore optional.
	HardwareUUID    string             `json:"hardware_uuid"`
	HardwareInfo    *hardwareInfoJSON  `json:"hardware_info"`
	InterfaceSet    []interfaceJSON    `json:"interface_set"`
	BootInterface   *interfaceJSON     `json:"boot_interface"`
	GatewayLinkIPv4 *interfaceLinkJSON `json:"gateway_link_ipv4"`

	// BIOSBootMethod is the boot method MAAS last recorded for the machine ("uefi", "pxe",
	// "ipxe", ...). MAAS builds the storage layout from it when commissioning ends, so a
	// layout made while it was not "uefi" has no EFI system partition. BootDisk and
	// StorageDevices are that layout as MAAS will hand it to curtin.
	BIOSBootMethod string              `json:"bios_boot_method"`
	BootDisk       *storageDeviceJSON  `json:"boot_disk"`
	StorageDevices []storageDeviceJSON `json:"blockdevice_set"`
}

// storageDeviceJSON is a MAAS block device reduced to what the deploy-layout check reads.
type storageDeviceJSON struct {
	ID         int                    `json:"id"`
	Partitions []storagePartitionJSON `json:"partitions"`
}

// storagePartitionJSON is one partition of a MAAS storage layout with its filesystem, if any.
type storagePartitionJSON struct {
	Filesystem *struct {
		FSType     string `json:"fstype"`
		MountPoint string `json:"mount_point"`
	} `json:"filesystem"`
}

// namedJSON covers the MAAS objects swallow only needs a name from.
type namedJSON struct {
	Name string `json:"name"`
}

// hardwareInfoJSON is MAAS's DMI-derived hardware description. Every field is a plain
// string that may be a placeholder like "Unknown"; callers decide what to keep.
type hardwareInfoJSON struct {
	SystemVendor  string `json:"system_vendor"`
	SystemProduct string `json:"system_product"`
	SystemSerial  string `json:"system_serial"`
	CPUModel      string `json:"cpu_model"`

	MainboardVendor          string `json:"mainboard_vendor"`
	MainboardProduct         string `json:"mainboard_product"`
	MainboardFirmwareVendor  string `json:"mainboard_firmware_vendor"`
	MainboardFirmwareVersion string `json:"mainboard_firmware_version"`
	MainboardFirmwareDate    string `json:"mainboard_firmware_date"`
	ChassisVendor            string `json:"chassis_vendor"`
	ChassisType              string `json:"chassis_type"`
}

// interfaceJSON is the MAAS network shape translated by network.go. IDs remain
// opaque outside the adapter even though MAAS serializes them as integers.
type interfaceJSON struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	// Parents names the interfaces a bond, VLAN, or bridge is built on; empty for a NIC and for a
	// host-internal bridge such as docker0.
	Parents []string `json:"parents"`
	// Vendor is the NIC's hardware vendor as commissioning read it; empty for software interfaces
	// such as veth pairs, which MAAS still types as physical, and for controller interfaces.
	Vendor        string              `json:"vendor"`
	MACAddress    string              `json:"mac_address"`
	Enabled       bool                `json:"enabled"`
	LinkConnected *bool               `json:"link_connected"`
	VLAN          *vlanJSON           `json:"vlan"`
	Links         []interfaceLinkJSON `json:"links"`
}

// interfaceLinkJSON retains MAAS vocabulary only until the network adapter maps it.
type interfaceLinkJSON struct {
	ID        int         `json:"id"`
	Mode      string      `json:"mode"`
	IPAddress string      `json:"ip_address"`
	Subnet    *subnetJSON `json:"subnet"`
}

// vlanJSON is the subset of a MAAS VLAN swallow reads, nested in interfaces and subnets. DHCPOn
// is MAAS serving DHCP on the VLAN itself; RelayVLAN, when not null, names the VLAN whose MAAS
// DHCP is relayed to this one. Either means the provisioner serves the VLAN's DHCP.
type vlanJSON struct {
	ID        int             `json:"id"`
	DHCPOn    bool            `json:"dhcp_on"`
	RelayVLAN json.RawMessage `json:"relay_vlan"`
}

// providerDHCP reports whether MAAS serves DHCP on the VLAN, directly or through a relay. A nil
// VLAN is a subnet MAAS reported without one, which swallow treats as not served.
func (v *vlanJSON) providerDHCP() bool {
	if v == nil {
		return false
	}
	relay := strings.TrimSpace(string(v.RelayVLAN))
	return v.DHCPOn || (relay != "" && relay != "null")
}

// subnetJSON is the subset of a MAAS subnet swallow reads. DNSServers is the subnet's Subnet DNS
// (decision 058); MAAS reports it as a list of address strings, empty when unset.
type subnetJSON struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	CIDR       string    `json:"cidr"`
	GatewayIP  string    `json:"gateway_ip"`
	Managed    bool      `json:"managed"`
	DNSServers []string  `json:"dns_servers"`
	VLAN       *vlanJSON `json:"vlan"`
}

// toDomainSubnet maps a MAAS subnet into swallow's NetworkSubnet, the one shape both the subnet
// catalog and a NIC's available subnets use.
func toDomainSubnet(subnet subnetJSON) provisioningdomain.NetworkSubnet {
	var dnsServers []string
	for _, server := range subnet.DNSServers {
		if trimmed := strings.TrimSpace(server); trimmed != "" {
			dnsServers = append(dnsServers, trimmed)
		}
	}
	return provisioningdomain.NetworkSubnet{
		ID:              strconv.Itoa(subnet.ID),
		Name:            subnet.Name,
		CIDR:            subnet.CIDR,
		GatewayAddress:  subnet.GatewayIP,
		Managed:         subnet.Managed,
		ProvisionerDHCP: subnet.VLAN.providerDHCP(),
		DNSServers:      dnsServers,
	}
}

type bootResourceJSON struct {
	ID           int    `json:"id"`
	Type         string `json:"type"`
	Name         string `json:"name"`
	Title        string `json:"title"`
	Architecture string `json:"architecture"`
	// BaseImage is an uploaded resource's base_image ("rhel/10"), the OS MAAS deploys it with. MAAS
	// reports it on a boot-resource detail; it is empty for synced resources.
	BaseImage string                         `json:"base_image"`
	Sets      map[string]bootResourceSetJSON `json:"sets"`
}

// bootResourceSetJSON is the deployable file set MAAS nests only in a boot-resource
// detail response. Size is MAAS's total_size for every file in the set, in bytes.
type bootResourceSetJSON struct {
	Version   string                          `json:"version"`
	SizeBytes int64                           `json:"size"`
	Complete  bool                            `json:"complete"`
	Files     map[string]bootResourceFileJSON `json:"files"`
}

// bootResourceFileJSON is one file within a boot-resource set. UploadURI is populated by a
// boot-resource create response for a file that still needs its bytes: it is the host-absolute
// path a chunked upload PUTs to until the file is complete. It is absent for synced resources
// and for files MAAS already holds.
type bootResourceFileJSON struct {
	Filename  string `json:"filename"`
	Complete  bool   `json:"complete"`
	UploadURI string `json:"upload_uri"`
}

type versionJSON struct {
	Version    string `json:"version"`
	Subversion string `json:"subversion"`
}

// maasStatusToDomain maps MAAS NODE_STATUS codes onto normalized machine statuses.
//
// The grouping follows MAAS's own SIMPLIFIED_NODE_STATUSES_MAP (src/maasserver/enum.py)
// so that swallow collapses lifecycle states the same way the MAAS UI does. The three
// codes MAAS leaves out of that map — MISSING, RESERVED and RETIRED — are mapped
// explicitly rather than to "unknown", because each has a clear equivalent.
//
// Mapping keys on the numeric code because that is MAAS's stable documented value;
// status_name is a display label and is carried separately as ProviderStatus. The values
// are swallow's own vocabulary (docs/decisions/048), so MAAS COMMISSIONING becomes
// `inspecting`: the MAAS word survives only in ProviderStatus.
var maasStatusToDomain = map[int]provisioningdomain.MachineStatus{
	0:  provisioningdomain.MachineStatusNew,        // NEW
	1:  provisioningdomain.MachineStatusInspecting, // COMMISSIONING
	2:  provisioningdomain.MachineStatusFailed,     // FAILED_COMMISSIONING
	3:  provisioningdomain.MachineStatusBroken,     // MISSING: MAAS cannot contact it
	4:  provisioningdomain.MachineStatusReady,      // READY
	5:  provisioningdomain.MachineStatusAllocated,  // RESERVED: held for a named deployment
	6:  provisioningdomain.MachineStatusDeployed,   // DEPLOYED
	7:  provisioningdomain.MachineStatusRetired,    // RETIRED
	8:  provisioningdomain.MachineStatusBroken,     // BROKEN
	9:  provisioningdomain.MachineStatusDeploying,  // DEPLOYING
	10: provisioningdomain.MachineStatusAllocated,  // ALLOCATED
	11: provisioningdomain.MachineStatusFailed,     // FAILED_DEPLOYMENT
	12: provisioningdomain.MachineStatusReleasing,  // RELEASING
	13: provisioningdomain.MachineStatusFailed,     // FAILED_RELEASING
	14: provisioningdomain.MachineStatusReleasing,  // DISK_ERASING
	15: provisioningdomain.MachineStatusFailed,     // FAILED_DISK_ERASING
	16: provisioningdomain.MachineStatusRescue,     // RESCUE_MODE
	17: provisioningdomain.MachineStatusRescue,     // ENTERING_RESCUE_MODE
	// A failed rescue transition leaves the Machine inside the rescue subsystem: MAAS refuses
	// Release from this state ("cannot be released ... 'Failed to exit rescue mode'") and the
	// resolution is to (re)issue exit rescue. Normalizing to `rescue` (not `failed`) makes the
	// recovery policy and UI treat it as the rescue problem it is, so Recover exits rescue and
	// then releases, and the user's Exit rescue action is available. The provider label is
	// preserved in ProviderStatus for diagnostics. See docs/decisions/033.
	18: provisioningdomain.MachineStatusRescue,  // FAILED_ENTERING_RESCUE_MODE
	19: provisioningdomain.MachineStatusRescue,  // EXITING_RESCUE_MODE
	20: provisioningdomain.MachineStatusRescue,  // FAILED_EXITING_RESCUE_MODE
	21: provisioningdomain.MachineStatusTesting, // TESTING
	22: provisioningdomain.MachineStatusFailed,  // FAILED_TESTING
}

var maasPowerStateToDomain = map[string]provisioningdomain.PowerState{
	"on":    provisioningdomain.PowerStateOn,
	"off":   provisioningdomain.PowerStateOff,
	"error": provisioningdomain.PowerStateError,
}

// bytesPerMBToGB converts the decimal megabytes MAAS reports for storage into the
// gigabytes the MAAS UI displays.
const bytesPerMBToGB = 1000

func toDomainMachine(m *machineJSON) *provisioningdomain.Machine {
	status, ok := maasStatusToDomain[m.Status]
	if !ok {
		status = provisioningdomain.MachineStatusUnknown
	}

	powerState, ok := maasPowerStateToDomain[strings.ToLower(m.PowerState)]
	powerControl := provisioningdomain.PowerControlOf(powerDriverOf(m.PowerType))
	// Without a driver nothing can query the power, so an error MAAS still holds is left over from
	// a driver the machine no longer has: for example the failed query of a refused Power
	// Configuration's check, which MAAS finishes after the driver was put back to none. It is
	// reported as unknown rather than as a fault. A recorded on or off is kept, because enlistment
	// records the power-off that ends it even without a driver (the enrollment wait relies on it).
	if !ok || (powerControl == provisioningdomain.PowerControlNone && powerState == provisioningdomain.PowerStateError) {
		powerState = provisioningdomain.PowerStateUnknown
	}

	machine := &provisioningdomain.Machine{
		ID:                  m.SystemID,
		Hostname:            m.Hostname,
		FQDN:                m.FQDN,
		Status:              status,
		ProviderStatus:      m.StatusName,
		PowerState:          powerState,
		PowerControl:        powerControl,
		Architecture:        m.Architecture,
		CPUCores:            m.CPUCount,
		MemoryMiB:           m.Memory,
		StorageGB:           m.Storage / bytesPerMBToGB,
		OSSystem:            m.OSystem,
		DistroSeries:        m.DistroSeries,
		HWEKernel:           m.HWEKernel,
		Locked:              m.Locked,
		CommissioningStatus: m.CommissioningStatusName,
		TestingStatus:       m.TestingStatusName,
		IPAddresses:         nicAddressesFirst(m),
		Tags:                m.TagNames,
	}

	// Carry the provider's error reason only for the failure states where it is meaningful.
	// MAAS keeps a stale error_description on a machine long after it recovers, so mirroring it
	// on a healthy machine would show a resolved error as if it were current.
	switch status {
	case provisioningdomain.MachineStatusFailed,
		provisioningdomain.MachineStatusBroken,
		provisioningdomain.MachineStatusRescue:
		machine.ErrorDescription = strings.TrimSpace(m.ErrorDescription)
	}

	if m.EphemeralDeploy != nil {
		machine.Ephemeral = *m.EphemeralDeploy
	}

	if m.Zone != nil {
		machine.Zone = m.Zone.Name
	}
	if m.Pool != nil {
		machine.ResourcePool = m.Pool.Name
	}
	if m.Pod != nil {
		machine.Pod = m.Pod.Name
	}

	machine.SystemUUID = m.HardwareUUID
	if hw := m.HardwareInfo; hw != nil {
		machine.SerialNumber = hw.SystemSerial
		// Placeholders like "Unknown" are dropped: MAAS reports them for every field a
		// vendor left blank, and mirroring them as if they were data makes a fleet look
		// as though it were all one make. See serverdomain hardware normalization.
		machine.SystemVendor = cleanField(hw.SystemVendor)
		machine.SystemProduct = cleanField(hw.SystemProduct)
		machine.CPUModel = cleanField(hw.CPUModel)
	}
	for _, iface := range m.InterfaceSet {
		// Skip blanks rather than carrying them: an empty identifier would match
		// every machine that also lacks one.
		if iface.MACAddress != "" {
			machine.MACAddresses = append(machine.MACAddresses, iface.MACAddress)
		}
	}
	if uefiLayoutWithoutESP(m) {
		machine.InspectionRequired = true
		machine.InspectionRequiredReason = uefiLayoutWithoutESPReason
	}

	return machine
}

// nicAddressesFirst returns the machine's addresses with the ones on an interface that has a
// hardware identity (hasHardwareIdentity: a NIC MAAS knows the vendor of, or a bond, VLAN, or bridge
// built on one) before the rest, keeping MAAS's order within each group. The first address is the
// one automation connects to (serverdomain.Server.PrimaryAddress), and on a host enrolled with its
// existing OS MAAS lists host-internal bridges (docker0, a libvirt network) in any position, first
// included, and may even make one the boot interface. Without vendor data for any interface the
// order stays MAAS's.
func nicAddressesFirst(m *machineJSON) []string {
	byName := make(map[string]interfaceJSON, len(m.InterfaceSet))
	for _, iface := range m.InterfaceSet {
		byName[iface.Name] = iface
	}
	onNIC := map[string]bool{}
	for _, iface := range m.InterfaceSet {
		if !hasHardwareIdentity(iface, byName, map[string]bool{}) {
			continue
		}
		for _, link := range iface.Links {
			if link.IPAddress != "" {
				onNIC[link.IPAddress] = true
			}
		}
	}
	if len(onNIC) == 0 {
		return m.IPAddresses
	}
	ordered := make([]string, 0, len(m.IPAddresses))
	for _, address := range m.IPAddresses {
		if onNIC[address] {
			ordered = append(ordered, address)
		}
	}
	for _, address := range m.IPAddresses {
		if !onNIC[address] {
			ordered = append(ordered, address)
		}
	}
	return ordered
}

// uefiLayoutWithoutESPReason explains InspectionRequired for a UEFI machine whose layout lacks
// an EFI system partition, and what fixes it.
const uefiLayoutWithoutESPReason = "MAAS boots this Server with UEFI, but its storage layout has no EFI system " +
	"partition because it was inspected while booting BIOS. Inspect the Server again before a disk deployment."

// uefiLayoutWithoutESP reports a machine MAAS records as booting UEFI whose boot disk carries
// a storage layout without an EFI system partition (a FAT filesystem mounted at /boot/efi). MAAS 3.7 builds the layout from the boot method recorded when commissioning ends,
// so a machine commissioned through a BIOS boot path keeps a BIOS layout — partition 1 left for
// curtin's bios_grub — even after it later boots UEFI. curtin then fails a disk deployment at
// partitioning ("Cannot find previous partition"). See docs/decisions/057.
//
// It reports true only when the data proves the mismatch: a non-UEFI boot method, an unknown
// boot disk, or a boot disk with no partitions (no layout yet) all report false.
func uefiLayoutWithoutESP(m *machineJSON) bool {
	if !strings.EqualFold(strings.TrimSpace(m.BIOSBootMethod), "uefi") || m.BootDisk == nil {
		return false
	}
	var bootDisk *storageDeviceJSON
	for index := range m.StorageDevices {
		if m.StorageDevices[index].ID == m.BootDisk.ID {
			bootDisk = &m.StorageDevices[index]
			break
		}
	}
	if bootDisk == nil {
		// Older responses embed the partitions only on boot_disk itself.
		bootDisk = m.BootDisk
	}
	if len(bootDisk.Partitions) == 0 {
		return false
	}
	for _, device := range m.StorageDevices {
		for _, partition := range device.Partitions {
			if isEFISystemPartition(partition) {
				return false
			}
		}
	}
	for _, partition := range bootDisk.Partitions {
		if isEFISystemPartition(partition) {
			return false
		}
	}
	return true
}

// isEFISystemPartition reports a partition formatted as FAT and mounted at /boot/efi, which is
// how MAAS's default UEFI layout provides the EFI system partition.
func isEFISystemPartition(partition storagePartitionJSON) bool {
	filesystem := partition.Filesystem
	if filesystem == nil || strings.TrimRight(strings.TrimSpace(filesystem.MountPoint), "/") != "/boot/efi" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(filesystem.FSType)) {
	case "fat32", "vfat", "fat16":
		return true
	default:
		return false
	}
}

// isMAASBootloaderOSSystem identifies bootstrap artifacts returned by the MAAS
// boot-resources endpoint alongside deployable operating systems. Passing one
// of these names to machine deploy would offer firmware plumbing as an OS.
func isMAASBootloaderOSSystem(osSystem string) bool {
	switch osSystem {
	case "bootloader", "grub-efi", "grub-efi-signed", "grub-ieee1275", "pxelinux":
		return true
	default:
		return false
	}
}

// bootResourceImageFields recognizes a MAAS resource that can appear in swallow's
// OS Image catalog and returns the provider identity fields used by deployment.
func bootResourceImageFields(r bootResourceJSON) (
	imageID, osSystem, release string,
	ok bool,
) {
	imageID = strings.TrimSpace(r.Name)
	if imageID == "" {
		return "", "", "", false
	}

	if strings.EqualFold(r.Type, "Uploaded") {
		osSystem = "custom"
		release = strings.TrimPrefix(imageID, "custom/")
	} else {
		var found bool
		osSystem, release, found = strings.Cut(imageID, "/")
		if !found || osSystem == "" || release == "" || isMAASBootloaderOSSystem(osSystem) {
			return "", "", "", false
		}
	}
	if release == "" {
		return "", "", "", false
	}
	return imageID, osSystem, release, true
}

// latestCompleteBootResourceSize returns the total bytes for the newest complete
// MAAS resource set. MAAS's own CLI selects the newest set by reverse-sorting the
// version keys, so the adapter follows the same ordering rather than map iteration.
func latestCompleteBootResourceSize(sets map[string]bootResourceSetJSON) int64 {
	var latestVersion string
	var sizeBytes int64
	found := false
	for version, set := range sets {
		if !set.Complete || set.SizeBytes <= 0 {
			continue
		}
		if version == "" {
			version = set.Version
		}
		if !found || version > latestVersion {
			latestVersion = version
			sizeBytes = set.SizeBytes
			found = true
		}
	}
	return sizeBytes
}

// hasCompleteBootResourceSet reports whether any of a boot resource's sets has finished
// staging. MAAS marks a set complete once all of its files have synced or uploaded, so this
// is the provider's own "deployable" signal — independent of the display size, which a
// complete set may still report as zero.
func hasCompleteBootResourceSet(sets map[string]bootResourceSetJSON) bool {
	for _, set := range sets {
		if set.Complete {
			return true
		}
	}
	return false
}

// toDomainOSImages converts MAAS boot resources into deployable images.
//
// MAAS reports one boot resource per name and architecture, where the architecture
// carries a kernel flavour ("amd64/hwe-22.04"). swallow only needs the CPU
// architecture, so entries collapse to one image per name and CPU architecture.
// Synced images derive their OS and release from names such as "ubuntu/jammy".
// Uploaded images are MAAS custom images: their opaque resource name remains the
// distro_series while the adapter supplies the required "custom" osystem.
func toDomainOSImages(resources []bootResourceJSON) []*provisioningdomain.OSImage {
	images := make([]*provisioningdomain.OSImage, 0, len(resources))
	byKey := make(map[string]int, len(resources))

	for _, r := range resources {
		imageID, osSystem, release, ok := bootResourceImageFields(r)
		if !ok {
			continue
		}

		arch, _, _ := strings.Cut(r.Architecture, "/")

		key := imageID + "|" + arch
		sizeBytes := latestCompleteBootResourceSize(r.Sets)
		complete := hasCompleteBootResourceSet(r.Sets)
		if index, duplicate := byKey[key]; duplicate {
			// Kernel subarchitecture variants are alternatives, not additive files. Use
			// the largest current set as a deterministic conservative display value, and
			// treat the image as deployable if any variant has finished staging.
			if sizeBytes > images[index].SizeBytes {
				images[index].SizeBytes = sizeBytes
			}
			if complete {
				images[index].Complete = true
			}
			if images[index].BaseImage == "" {
				images[index].BaseImage = uploadedBaseImage(r)
			}
			continue
		}
		byKey[key] = len(images)

		name := r.Title
		if name == "" {
			name = imageID
		}

		images = append(images, &provisioningdomain.OSImage{
			ID:           imageID,
			Name:         name,
			OSSystem:     osSystem,
			Release:      release,
			Architecture: arch,
			SizeBytes:    sizeBytes,
			Complete:     complete,
			BaseImage:    uploadedBaseImage(r),
		})
	}

	return images
}

// uploadedBaseImage returns an uploaded resource's base_image. A synced resource reports none of
// its own, and MAAS may echo one on it, so only Uploaded resources carry it into the catalog.
func uploadedBaseImage(r bootResourceJSON) string {
	if !strings.EqualFold(r.Type, "Uploaded") {
		return ""
	}
	return strings.TrimSpace(r.BaseImage)
}

// deletableBootResourceIDs returns the numeric ids of the uploaded (custom) boot resources
// whose name and CPU architecture match the catalog image. It mirrors toDomainOSImages'
// identity — the resource name is the image ID and only its CPU architecture is compared —
// so a catalog row maps back to exactly the resources that back it. Synced resources are
// excluded: they are provider-owned mirrors MAAS would re-sync after deletion.
func deletableBootResourceIDs(resources []bootResourceJSON, imageID, architecture string) []int {
	var ids []int
	for _, r := range resources {
		if !strings.EqualFold(r.Type, "Uploaded") {
			continue
		}
		if strings.TrimSpace(r.Name) != imageID {
			continue
		}
		arch, _, _ := strings.Cut(r.Architecture, "/")
		if arch != architecture {
			continue
		}
		ids = append(ids, r.ID)
	}
	return ids
}

// maasPlaceholders are the strings MAAS fills a DMI field with when the vendor left it
// blank. They are not identity and not data, so they are dropped from display fields.
var maasPlaceholders = map[string]bool{
	"unknown":        true,
	"":               true,
	"not specified":  true,
	"default string": true,
	"none":           true,
	"n/a":            true,
}

// cleanField blanks a MAAS placeholder so a mirrored hardware field is either real or
// empty, never the literal "Unknown".
func cleanField(value string) string {
	trimmed := strings.TrimSpace(value)
	if maasPlaceholders[strings.ToLower(trimmed)] {
		return ""
	}
	return trimmed
}

// matchesFilter applies the domain filter in swallow, because the MAAS machines
// endpoint has no equivalent free-text or normalized-status query.
func matchesFilter(m *provisioningdomain.Machine, filter provisioningdomain.MachineFilter) bool {
	if filter.Status != "" && m.Status != filter.Status {
		return false
	}
	if filter.Keyword != "" {
		keyword := strings.ToLower(filter.Keyword)
		if !strings.Contains(strings.ToLower(m.Hostname), keyword) &&
			!strings.Contains(strings.ToLower(m.FQDN), keyword) {
			return false
		}
	}
	return true
}
