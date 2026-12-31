package domain

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// BootISOMountStatus is the outcome of a Boot ISO mount so far. The values are the published
// `status` of the Boot ISO mount API (contract boot-isos.md).
type BootISOMountStatus string

const (
	// BootISOMountRunning means the API process that accepted the mount is still working on it.
	BootISOMountRunning BootISOMountStatus = "running"
	// BootISOMountSucceeded means the ISO is mounted and the BMC accepted the power-on. It says
	// nothing about whether the machine has enrolled.
	BootISOMountSucceeded BootISOMountStatus = "succeeded"
	// BootISOMountFailed means the mount ended with a BootISOMountFailure. The ISO may be mounted
	// all the same when AppliedAt is set.
	BootISOMountFailed BootISOMountStatus = "failed"
)

// BootISOMountFailureCode classifies why a mount failed. The values are the published `error.code`
// of the Boot ISO mount API.
type BootISOMountFailureCode string

const (
	// BootISOMountBMCUnreachable means the BMC did not answer, stayed busy, or rejected the account,
	// or the mount ran out of time.
	BootISOMountBMCUnreachable BootISOMountFailureCode = "bmc_unreachable"
	// BootISOMountUnsupported means the BMC lacks, or refuses, a function the mount needs.
	BootISOMountUnsupported BootISOMountFailureCode = "boot_media_unsupported"
	// BootISOMountRejected means the BMC refused the ISO, the boot direction, or the restart.
	BootISOMountRejected BootISOMountFailureCode = "boot_media_rejected"
	// BootISOMountHostRunning means the machine is not off and the user did not agree to a restart.
	// Nothing was changed.
	BootISOMountHostRunning BootISOMountFailureCode = "host_running"
	// BootISOMountServerExists means the machine already is a Server. Nothing was changed.
	BootISOMountServerExists BootISOMountFailureCode = "server_exists"
	// BootISOMountInterrupted means the API process stopped during the mount. It cannot be resumed,
	// because the BMC account existed only in that process.
	BootISOMountInterrupted BootISOMountFailureCode = "interrupted"
	// BootISOMountInternal means swallow itself failed; the cause is in the log.
	BootISOMountInternal BootISOMountFailureCode = "internal_error"
)

// BootISOMountFailure is why a mount failed: a code to branch on and a sentence for people, which
// carries the BMC's own explanation when it gave one and never a credential.
type BootISOMountFailure struct {
	Code    BootISOMountFailureCode
	Message string
}

const (
	// BootISOMountRetention is how long a mount is kept, and so how long a Server can still be
	// recognized from it. A machine enrolls within minutes of booting the ISO.
	BootISOMountRetention = 24 * time.Hour
	// BootISOMountStaleAfter is how old a running mount may be before its process is taken to have
	// stopped without recording it. It is longer than any mount can run (see the use case's limit),
	// so a live one is never mistaken for stale.
	BootISOMountStaleAfter = 10 * time.Minute
	// MaxRunningBootISOMounts bounds the mounts running at once in the installation, so one request
	// loop cannot tie up the API process with BMC connections.
	MaxRunningBootISOMounts = 32
)

// BootISOMount is one attempt to boot a machine that is not a Server yet from a Boot ISO, through
// its BMC (decision 047). It is the record of an action, not desired state: there is no resource to
// hold an intent until the provisioner enrolls the machine.
//
// It never holds the BMC account. The account arrives with the request, lives in the API process's
// memory until the mount ends, and is why the mount runs there and not as a Workflow.
type BootISOMount struct {
	ID    string
	ISOID string
	// IntegrationID is the Boot ISO's provisioner Integration, into which the machine enrolls.
	IntegrationID string
	// BMCAddress is the normalized address (NormalizeBMCAddress). It identifies the BMC: only one
	// mount runs on it at a time.
	BMCAddress string
	Status     BootISOMountStatus
	// Phase is the step running now, or the last one a finished mount reached. PhaseEndsAt is set
	// only for a phase with a known end (settling).
	Phase          BootMediaPhase
	PhaseStartedAt time.Time
	PhaseEndsAt    *time.Time
	Failure        *BootISOMountFailure
	StartedAt      time.Time
	// AppliedAt is when the BMC confirmed the ISO and the boot direction, nil before that. From then
	// on the machine boots the ISO, so the mount can be matched to a Server however it ends.
	AppliedAt   *time.Time
	FinishedAt  *time.Time
	RequestedBy string
	// HostUUID is the hardware UUID the BMC reported, "" when it reported none.
	HostUUID string
	// BootOverride is the persistence the BMC accepted, as in BootMediaSetting.
	BootOverride string
	// ServerID is the Server the machine became, "" until it is recognized.
	ServerID string
}

// Observed returns the mount as it reads at now: a running one whose process stopped without
// recording it reads as interrupted. The stored record is not changed.
func (m BootISOMount) Observed(now time.Time) BootISOMount {
	if m.Status != BootISOMountRunning || now.Sub(m.StartedAt) < BootISOMountStaleAfter {
		return m
	}
	ended := m.StartedAt.Add(BootISOMountStaleAfter)
	m.Status, m.PhaseEndsAt, m.FinishedAt = BootISOMountFailed, nil, &ended
	m.Failure = InterruptedBootISOMount()
	return m
}

// InterruptedBootISOMount is the failure of a mount whose API process stopped.
func InterruptedBootISOMount() *BootISOMountFailure {
	return &BootISOMountFailure{Code: BootISOMountInterrupted, Message: "The API service stopped during the mount. Start it again."}
}

// BootISOMountMatch says whether a mount and a Server are the same machine.
type BootISOMountMatch int

const (
	// BootISOMountDiffers means the two are different machines, or cannot be shown to be the same.
	BootISOMountDiffers BootISOMountMatch = iota
	// BootISOMountMatches means they are the same machine.
	BootISOMountMatches
	// BootISOMountNeedsBMC means a UUID is missing, so only the BMC address can tell.
	BootISOMountNeedsBMC
)

// MatchHost compares the mount's machine with a Server's hardware UUID. Two UUIDs decide alone: a
// different one is never outweighed by an equal address, which BMCs reuse when hardware is swapped.
func (m BootISOMount) MatchHost(systemUUID string) BootISOMountMatch {
	mount, server := canonicalUUID(m.HostUUID), canonicalUUID(systemUUID)
	switch {
	case mount == "" || server == "":
		return BootISOMountNeedsBMC
	case mount == server || swapUUIDFields(mount) == server:
		return BootISOMountMatches
	default:
		return BootISOMountDiffers
	}
}

// OnBMC reports whether address names the mount's BMC, comparing only the host: a provisioner may
// keep the address without the port, for a driver that does not speak HTTPS.
func (m BootISOMount) OnBMC(address string) bool {
	mount, _, mountOK := splitBMCAddress(m.BMCAddress)
	other, _, otherOK := splitBMCAddress(address)
	return mountOK && otherOK && mount == other
}

// SharesHostUUID reports whether two hardware UUIDs identify the same machine. Unlike
// ServerRepository.FindByHardware, which matches stored text exactly, it accepts what differs
// between a BMC's and an OS's reading of one SMBIOS UUID: case, dashes, and the byte order of the
// first three fields. A missing or placeholder UUID identifies nothing.
func SharesHostUUID(a, b string) bool {
	return BootISOMount{HostUUID: a}.MatchHost(b) == BootISOMountMatches
}

// boardPlaceholderUUID is the UUID that many boards ship with when the vendor never set one, so it
// identifies no machine.
const boardPlaceholderUUID = "03000200040005000006000700080009"

// canonicalUUID returns the UUID as 32 lowercase hex digits, or "" when it is not a UUID or is a
// placeholder that many machines share.
func canonicalUUID(value string) string {
	if meaningfulIdentifier(value) == "" {
		return ""
	}
	digits := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "-", ""))
	raw, err := hex.DecodeString(digits)
	if err != nil || len(raw) != 16 {
		return ""
	}
	if digits == boardPlaceholderUUID || strings.Trim(digits, "0") == "" || strings.Trim(digits, "f") == "" {
		return ""
	}
	return digits
}

// swapUUIDFields reverses the bytes of the first three fields of a canonical UUID: SMBIOS stores
// them little-endian, and some firmware reports them unconverted.
func swapUUIDFields(digits string) string {
	reverse := func(field string) string {
		var out strings.Builder
		for i := len(field) - 2; i >= 0; i -= 2 {
			out.WriteString(field[i : i+2])
		}
		return out.String()
	}
	return reverse(digits[0:8]) + reverse(digits[8:12]) + reverse(digits[12:16]) + digits[16:]
}

// bmcHostname is the shape of a DNS hostname.
var bmcHostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62})(\.[a-z0-9]([a-z0-9-]{0,62}))*\.?$`)

// isBMCHostname reports whether a host that is not an IP address can be a hostname, so a typo is
// refused at once instead of timing out. One whose last label is a number is a mistyped IPv4 address.
func isBMCHostname(host string) bool {
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	_, err := strconv.Atoi(labels[len(labels)-1])
	return bmcHostname.MatchString(host) && err != nil
}

// NormalizeBMCAddress validates a BMC address a user typed — a host, host:port, or
// https://host[:port] — and returns it as host or host:port, lower case, without the default port,
// so one BMC has one spelling. http:// is refused because the account would travel in clear text.
// A failure wraps ErrInvalidBootISOMount and never repeats the input, which may carry a password.
func NormalizeBMCAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: the BMC address is required", ErrInvalidBootISOMount)
	}
	refused := fmt.Errorf("%w: the BMC address must be a host, host:port, or https://host[:port]", ErrInvalidBootISOMount)
	if scheme, _, found := strings.Cut(trimmed, "://"); found && !strings.EqualFold(scheme, "https") {
		return "", refused
	}
	if parsed, err := url.Parse(withHTTPS(trimmed)); err != nil || parsed.User != nil ||
		strings.Trim(parsed.Path, "/") != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", refused
	}
	host, port, ok := splitBMCAddress(trimmed)
	if !ok {
		return "", refused
	}
	if _, err := netip.ParseAddr(host); err != nil && !isBMCHostname(host) {
		return "", refused
	}
	if port == "443" {
		if strings.Contains(host, ":") {
			return "[" + host + "]", nil
		}
		return host, nil
	}
	return net.JoinHostPort(host, port), nil
}

// SameBMC reports whether two addresses name the same BMC service: the same host and port, with
// the scheme's default port when none is given. It accepts any form an address is stored in,
// including a Redfish service root.
func SameBMC(a, b string) bool {
	hostA, portA, okA := splitBMCAddress(a)
	hostB, portB, okB := splitBMCAddress(b)
	return okA && okB && hostA == hostB && portA == portB
}

// splitBMCAddress returns the lower-case host and the port of an address in any stored form: a bare
// host or IPv6 address, host:port, or a URL.
func splitBMCAddress(address string) (host, port string, ok bool) {
	address = strings.TrimSpace(address)
	if ip, err := netip.ParseAddr(address); err == nil {
		return ip.String(), "443", true
	}
	parsed, err := url.Parse(withHTTPS(address))
	if err != nil || parsed.Hostname() == "" {
		return "", "", false
	}
	host, port = strings.ToLower(parsed.Hostname()), parsed.Port()
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
	}
	if port == "" {
		port = "443"
		if strings.EqualFold(parsed.Scheme, "http") {
			port = "80"
		}
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return "", "", false
	}
	return host, port, true
}

// withHTTPS gives an address without a scheme https, bracketing a bare IPv6 address.
func withHTTPS(address string) string {
	if strings.Contains(address, "://") {
		return address
	}
	if ip, err := netip.ParseAddr(address); err == nil && ip.Is6() {
		address = "[" + address + "]"
	}
	return "https://" + address
}

// BootISOMountStore persists Boot ISO mounts for BootISOMountRetention. No method accepts or
// returns a BMC account. Implementations are safe for concurrent use.
type BootISOMountStore interface {
	// Create stores a running mount. It returns ErrBootISOMountRunning when one is already running
	// on the same BMC; two concurrent calls never both succeed.
	Create(ctx context.Context, mount *BootISOMount) error
	// Update replaces the progress and outcome of the mount while it is still running, and does
	// nothing when it is not, so a late write cannot revive a finished mount. It never changes the
	// identity fields or ServerID.
	Update(ctx context.Context, mount *BootISOMount) error
	// InterruptStale marks the running mounts that started before the given time as failed with
	// InterruptedBootISOMount, so an abandoned one does not keep its BMC from being used again.
	InterruptStale(ctx context.Context, startedBefore time.Time) error
	// CountRunning counts the running mounts.
	CountRunning(ctx context.Context) (int, error)
	// ListByISO returns the mounts of one Boot ISO that started at or after since, newest first.
	ListByISO(ctx context.Context, isoID string, since time.Time) ([]*BootISOMount, error)
	// ListUnrecognized returns the mounts applied at or after since that have no Server, most
	// recently applied first. An empty integrationID means every Integration.
	ListUnrecognized(ctx context.Context, integrationID string, since time.Time) ([]*BootISOMount, error)
	// SetServer records the Server the mounts' machine became, on those that have none yet.
	SetServer(ctx context.Context, ids []string, serverID string) error
	// CountHolding counts the mounts that still need the Boot ISO's file: running ones that started
	// at or after runningSince, and those applied at or after appliedSince that have no Server.
	CountHolding(ctx context.Context, isoID string, runningSince, appliedSince time.Time) (int, error)
}

var (
	// ErrInvalidBootISOMount marks invalid mount input. Its message is for the user.
	ErrInvalidBootISOMount = errors.New("invalid boot ISO mount")
	// ErrBootISOMountRunning means a mount is already running on the BMC.
	ErrBootISOMountRunning = errors.New("a boot ISO mount is already running on this BMC; wait until it finishes")
	// ErrBootISOMountServerExists means the BMC belongs to a present Server.
	ErrBootISOMountServerExists = errors.New("this BMC belongs to an existing server")
	// ErrTooManyBootISOMounts means MaxRunningBootISOMounts are already running.
	ErrTooManyBootISOMounts = errors.New("too many boot ISO mounts are running; wait until some finish")
)
