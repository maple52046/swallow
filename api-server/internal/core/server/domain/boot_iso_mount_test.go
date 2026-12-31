package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// One BMC has one spelling, whatever form the user typed, and a form that would send the account in
// clear text or that is a typo is refused.
func TestNormalizeBMCAddress(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		refused bool
	}{
		{name: "IPv4", input: " 10.0.0.5 ", want: "10.0.0.5"},
		{name: "hostname is lower-cased", input: "BMC-07.Lab.example", want: "bmc-07.lab.example"},
		{name: "default port is dropped", input: "10.0.0.5:443", want: "10.0.0.5"},
		{name: "other port is kept", input: "10.0.0.5:8443", want: "10.0.0.5:8443"},
		{name: "https URL", input: "HTTPS://10.0.0.5/", want: "10.0.0.5"},
		{name: "https URL with a port", input: "https://bmc-07:8443", want: "bmc-07:8443"},
		{name: "bare IPv6", input: "FD00::5", want: "[fd00::5]"},
		{name: "IPv6 with a port", input: "[fd00::5]:8443", want: "[fd00::5]:8443"},
		{name: "empty", input: "  ", refused: true},
		{name: "http would expose the account", input: "http://10.0.0.5", refused: true},
		{name: "credentials in the address", input: "https://admin:hunter2@10.0.0.5", refused: true},
		{name: "credentials without a scheme", input: "admin:hunter2@10.0.0.5", refused: true},
		{name: "a path", input: "10.0.0.5/redfish/v1", refused: true},
		{name: "a query", input: "10.0.0.5?x=1", refused: true},
		{name: "two addresses", input: "10.0.0.5 10.0.0.6", refused: true},
		{name: "a list", input: "10.0.0.5,10.0.0.6", refused: true},
		{name: "mistyped IPv4", input: "10.0.0.500", refused: true},
		{name: "short IPv4", input: "10.0.5", refused: true},
		{name: "port out of range", input: "10.0.0.5:70000", refused: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeBMCAddress(tc.input)
			if tc.refused {
				if !errors.Is(err, ErrInvalidBootISOMount) {
					t.Fatalf("NormalizeBMCAddress(%q) = %q, %v; want ErrInvalidBootISOMount", tc.input, got, err)
				}
				if strings.Contains(err.Error(), "hunter2") {
					t.Errorf("error %q repeats a password from the address", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("NormalizeBMCAddress(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
			}
			if again, err := NormalizeBMCAddress(got); err != nil || again != got {
				t.Errorf("NormalizeBMCAddress(%q) = %q, %v; want it unchanged", got, again, err)
			}
		})
	}
}

func TestSameBMC(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"service root and address", "https://10.0.0.5/redfish/v1", "10.0.0.5", true},
		{"service root with a port", "https://10.0.0.5:8443/redfish/v1", "10.0.0.5:8443", true},
		{"two BMCs behind one address", "https://10.0.0.5:8443/redfish/v1", "10.0.0.5:8444", false},
		{"other host", "https://10.0.0.6/redfish/v1", "10.0.0.5", false},
		{"never probed", "", "10.0.0.5", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameBMC(tc.a, tc.b); got != tc.want {
				t.Errorf("SameBMC(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// Two UUIDs decide alone; only a missing one leaves the question to the BMC address.
func TestBootISOMountMatchHost(t *testing.T) {
	const uuid = "7DD64000-D6C1-11EF-8000-74563CBCFD7D"
	tests := []struct {
		name          string
		mount, server string
		want          BootISOMountMatch
	}{
		{"same text", uuid, uuid, BootISOMountMatches},
		{"case", uuid, strings.ToLower(uuid), BootISOMountMatches},
		{"dashes", uuid, "7dd64000d6c111ef800074563cbcfd7d", BootISOMountMatches},
		{"byte order of the first three fields", uuid, "0040d67d-c1d6-ef11-8000-74563cbcfd7d", BootISOMountMatches},
		{"other machine", uuid, "11111111-2222-3333-4444-555555555555", BootISOMountDiffers},
		{"only the last fields swapped", uuid, "7DD64000-D6C1-11EF-0080-74563CBCFD7D", BootISOMountDiffers},
		{"BMC reports none", "", uuid, BootISOMountNeedsBMC},
		{"provisioner reports none", uuid, "", BootISOMountNeedsBMC},
		{"zero UUID", "00000000-0000-0000-0000-000000000000", uuid, BootISOMountNeedsBMC},
		{"undashed zero UUID", strings.Repeat("0", 32), strings.Repeat("0", 32), BootISOMountNeedsBMC},
		{"board default on both sides", "03000200-0400-0500-0006-000700080009", "03000200-0400-0500-0006-000700080009", BootISOMountNeedsBMC},
		{"not a UUID", "Not Specified", uuid, BootISOMountNeedsBMC},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := (BootISOMount{HostUUID: tc.mount}).MatchHost(tc.server); got != tc.want {
				t.Errorf("MatchHost(%q) of %q = %v, want %v", tc.server, tc.mount, got, tc.want)
			}
			if got, want := SharesHostUUID(tc.mount, tc.server), tc.want == BootISOMountMatches; got != want {
				t.Errorf("SharesHostUUID(%q, %q) = %v, want %v", tc.mount, tc.server, got, want)
			}
		})
	}
}

func TestBootISOMountOnBMC(t *testing.T) {
	mount := BootISOMount{BMCAddress: "10.0.0.5:8443"}
	for address, want := range map[string]bool{
		"10.0.0.5": true, "10.0.0.5:623": true, "https://10.0.0.5": true, "10.0.0.6": false, "": false,
	} {
		if got := mount.OnBMC(address); got != want {
			t.Errorf("OnBMC(%q) = %v, want %v (only the host counts)", address, got, want)
		}
	}
}

// A running mount whose process stopped reads as interrupted once it is older than any mount can
// run, and what it had applied still counts.
func TestBootISOMountObserved(t *testing.T) {
	started := time.Date(2027, 1, 2, 2, 0, 0, 0, time.UTC)
	applied := started.Add(4 * time.Minute)
	running := BootISOMount{Status: BootISOMountRunning, StartedAt: started, AppliedAt: &applied, PhaseEndsAt: &applied}

	if got := running.Observed(started.Add(BootISOMountStaleAfter - time.Second)); got.Status != BootISOMountRunning || got.Failure != nil {
		t.Errorf("Observed before the limit = %+v, want it running", got)
	}
	got := running.Observed(started.Add(BootISOMountStaleAfter))
	if got.Status != BootISOMountFailed || got.Failure == nil || got.Failure.Code != BootISOMountInterrupted || got.FinishedAt == nil || got.PhaseEndsAt != nil {
		t.Errorf("Observed at the limit = %+v, want interrupted and finished", got)
	}
	if got.AppliedAt == nil {
		t.Error("Observed dropped AppliedAt; the machine still boots the ISO")
	}
	succeeded := BootISOMount{Status: BootISOMountSucceeded, StartedAt: started}
	if got := succeeded.Observed(started.Add(time.Hour)); got.Status != BootISOMountSucceeded {
		t.Errorf("Observed of a finished mount = %+v, want it unchanged", got)
	}
}
