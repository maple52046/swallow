package maas

import (
	"encoding/json"
	"testing"

	provisioningdomain "github.com/maple52046/swallow/internal/core/provisioning/domain"
)

// The machine's power_type is classified into its power control with the same rule the Power
// Configuration uses: no driver, MAAS's manual driver, or any other driver MAAS switches itself.
func TestToDomainMachinePowerControl(t *testing.T) {
	cases := []struct {
		body string
		want provisioningdomain.PowerControl
	}{
		{`{"system_id":"abc","power_type":""}`, provisioningdomain.PowerControlNone},
		{`{"system_id":"abc"}`, provisioningdomain.PowerControlNone},
		{`{"system_id":"abc","power_type":"manual"}`, provisioningdomain.PowerControlManual},
		{`{"system_id":"abc","power_type":"ipmi"}`, provisioningdomain.PowerControlAutomatic},
		{`{"system_id":"abc","power_type":"lxd"}`, provisioningdomain.PowerControlAutomatic},
	}
	for _, tc := range cases {
		var parsed machineJSON
		if err := json.Unmarshal([]byte(tc.body), &parsed); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.body, err)
		}
		if got := toDomainMachine(&parsed).PowerControl; got != tc.want {
			t.Errorf("toDomainMachine(%s).PowerControl = %q, want %q", tc.body, got, tc.want)
		}
	}
}

// A machine without a driver cannot have a current power error: one MAAS still holds is left over
// from a removed driver and reads as unknown, while a recorded on or off (enlistment's power-off)
// is kept. A driver's own error is reported.
func TestToDomainMachineStalePowerError(t *testing.T) {
	cases := []struct {
		body string
		want provisioningdomain.PowerState
	}{
		{`{"system_id":"abc","power_type":"","power_state":"error"}`, provisioningdomain.PowerStateUnknown},
		{`{"system_id":"abc","power_type":"","power_state":"off"}`, provisioningdomain.PowerStateOff},
		{`{"system_id":"abc","power_type":"ipmi","power_state":"error"}`, provisioningdomain.PowerStateError},
	}
	for _, tc := range cases {
		var parsed machineJSON
		if err := json.Unmarshal([]byte(tc.body), &parsed); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.body, err)
		}
		if got := toDomainMachine(&parsed).PowerState; got != tc.want {
			t.Errorf("toDomainMachine(%s).PowerState = %q, want %q", tc.body, got, tc.want)
		}
	}
}

// The Deploy path treats an explicit ephemeral_deploy=false as evidence that MAAS
// ignored an ephemeral request, and silence as no evidence at all. That distinction only
// survives while the field is a pointer, so it is pinned here: flattening it to a plain
// bool would make every MAAS that predates the field look like it had refused.
func TestMachineJSON_EphemeralAbsenceIsDistinctFromFalse(t *testing.T) {
	cases := []struct {
		name         string
		body         string
		wantReported bool
		wantValue    bool
	}{
		{
			name:         "reported true",
			body:         `{"system_id":"abc","ephemeral_deploy":true}`,
			wantReported: true,
			wantValue:    true,
		},
		{
			name:         "reported false",
			body:         `{"system_id":"abc","ephemeral_deploy":false}`,
			wantReported: true,
			wantValue:    false,
		},
		{
			name:         "not reported at all",
			body:         `{"system_id":"abc"}`,
			wantReported: false,
		},
		{
			name:         "reported null",
			body:         `{"system_id":"abc","ephemeral_deploy":null}`,
			wantReported: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var parsed machineJSON
			if err := json.Unmarshal([]byte(tc.body), &parsed); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			reported := parsed.EphemeralDeploy != nil
			if reported != tc.wantReported {
				t.Fatalf("reported: got %v, want %v", reported, tc.wantReported)
			}
			if reported && *parsed.EphemeralDeploy != tc.wantValue {
				t.Errorf("value: got %v, want %v", *parsed.EphemeralDeploy, tc.wantValue)
			}

			// The domain type carries no notion of "unknown", so an unreported field
			// has to land as false. That is why the pointer is checked before the
			// domain value is trusted as a contradiction.
			machine := toDomainMachine(&parsed)
			if machine.Ephemeral != tc.wantValue {
				t.Errorf("domain machine: got %v, want %v", machine.Ephemeral, tc.wantValue)
			}
		})
	}
}

func TestToDomainMachine_CarriesTheProviderKernelLabel(t *testing.T) {
	var parsed machineJSON
	if err := json.Unmarshal([]byte(`{"system_id":"abc","hwe_kernel":"ga-24.04"}`), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got := toDomainMachine(&parsed).HWEKernel; got != "ga-24.04" {
		t.Errorf("got %q, want ga-24.04", got)
	}
}

// A machine's addresses list the ones on a NIC first (MAAS knows its vendor, or the interface is built
// on such a NIC), so a host enrolled with its existing OS whose Docker bridge MAAS lists first is
// reached at its NIC; without vendor data the order stays MAAS's.
func TestToDomainMachineListsNICAddressesFirst(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "a bridge MAAS lists first and marks as boot",
			body: `{"system_id":"abc","ip_addresses":["172.17.0.1","10.95.37.165","192.168.122.1"],
				"boot_interface":{"id":1,"name":"docker0"},
				"interface_set":[
					{"id":1,"name":"docker0","links":[{"ip_address":"172.17.0.1"}]},
					{"id":2,"name":"eno1","vendor":"Intel Corporation","links":[{"ip_address":"10.95.37.165"}]},
					{"id":3,"name":"virbr0","links":[{"ip_address":"192.168.122.1"}]}]}`,
			want: []string{"10.95.37.165", "172.17.0.1", "192.168.122.1"},
		},
		{
			name: "a bridge built on a NIC counts as the NIC",
			body: `{"system_id":"abc","ip_addresses":["172.17.0.1","10.0.0.5"],
				"interface_set":[
					{"id":1,"name":"docker0","links":[{"ip_address":"172.17.0.1"}]},
					{"id":2,"name":"eth0","vendor":"Red Hat, Inc.","links":[]},
					{"id":3,"name":"br0","parents":["eth0"],"links":[{"ip_address":"10.0.0.5"}]}]}`,
			want: []string{"10.0.0.5", "172.17.0.1"},
		},
		{
			name: "no vendor data",
			body: `{"system_id":"abc","ip_addresses":["172.17.0.1","10.0.0.5"],
				"interface_set":[
					{"id":1,"name":"docker0","links":[{"ip_address":"172.17.0.1"}]},
					{"id":2,"name":"eth0","links":[{"ip_address":"10.0.0.5"}]}]}`,
			want: []string{"172.17.0.1", "10.0.0.5"},
		},
	}
	for _, tc := range cases {
		var parsed machineJSON
		if err := json.Unmarshal([]byte(tc.body), &parsed); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		got := toDomainMachine(&parsed).IPAddresses
		if len(got) != len(tc.want) {
			t.Errorf("%s: IPAddresses = %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: IPAddresses = %v, want %v", tc.name, got, tc.want)
				break
			}
		}
	}
}

// Only an uploaded resource carries a base image; a synced resource's base_image is not one.
func TestToDomainOSImagesBaseImage(t *testing.T) {
	var resources []bootResourceJSON
	body := `[
	  {"id": 1, "type": "Uploaded", "name": "rocky-10", "architecture": "amd64/generic", "base_image": " rhel/10 "},
	  {"id": 2, "type": "Synced", "name": "ubuntu/noble", "architecture": "amd64/generic", "base_image": "ubuntu/noble"}
	]`
	if err := json.Unmarshal([]byte(body), &resources); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	images := toDomainOSImages(resources)
	got := map[string]string{}
	for _, image := range images {
		got[image.ID] = image.BaseImage
	}
	if got["rocky-10"] != "rhel/10" {
		t.Errorf("uploaded base image: got %q, want rhel/10", got["rocky-10"])
	}
	if base, ok := got["ubuntu/noble"]; !ok || base != "" {
		t.Errorf("synced base image: got %q (present %t), want empty", base, ok)
	}
}
