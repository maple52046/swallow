package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	provisioningdomain "github.com/maple52046/swallow/internal/core/provisioning/domain"
)

type bootISORepoFake struct {
	isos      map[string]*provisioningdomain.BootISO
	createErr error
}

func (r *bootISORepoFake) Create(_ context.Context, iso *provisioningdomain.BootISO) error {
	if r.createErr != nil {
		return r.createErr
	}
	r.isos[iso.ID] = iso
	return nil
}

func (r *bootISORepoFake) FindByID(_ context.Context, id string) (*provisioningdomain.BootISO, error) {
	if iso, ok := r.isos[id]; ok {
		return iso, nil
	}
	return nil, provisioningdomain.ErrBootISONotFound
}

func (r *bootISORepoFake) List(_ context.Context, filter provisioningdomain.BootISOFilter) ([]*provisioningdomain.BootISO, error) {
	var out []*provisioningdomain.BootISO
	for _, iso := range r.isos {
		if filter.IntegrationID != "" && iso.IntegrationID != filter.IntegrationID {
			continue
		}
		if len(filter.IntegrationIDs) > 0 && !containsString(filter.IntegrationIDs, iso.IntegrationID) {
			continue
		}
		out = append(out, iso)
	}
	return out, nil
}

func (r *bootISORepoFake) Update(_ context.Context, iso *provisioningdomain.BootISO) error {
	if _, ok := r.isos[iso.ID]; !ok {
		return provisioningdomain.ErrBootISONotFound
	}
	stored := *iso
	r.isos[iso.ID] = &stored
	return nil
}

func (r *bootISORepoFake) Delete(_ context.Context, id string) error {
	if _, ok := r.isos[id]; !ok {
		return provisioningdomain.ErrBootISONotFound
	}
	delete(r.isos, id)
	return nil
}

type bootISOIntegrationsFake map[string]string

// testProvisionerKind is the provider kind of every fake provisioner Integration.
const testProvisionerKind = "test-provisioner"

func (f bootISOIntegrationsFake) Find(_ context.Context, id string) (*provisioningdomain.ProvisionerIntegration, error) {
	if site, ok := f[id]; ok {
		return &provisioningdomain.ProvisionerIntegration{ID: id, SiteID: site, ProviderKind: testProvisionerKind}, nil
	}
	return nil, provisioningdomain.ErrIntegrationNotProvisioner
}

func (f bootISOIntegrationsFake) ListBySite(_ context.Context, siteID string) ([]provisioningdomain.ProvisionerIntegration, error) {
	var out []provisioningdomain.ProvisionerIntegration
	for id, site := range f {
		if site == siteID {
			out = append(out, provisioningdomain.ProvisionerIntegration{ID: id, SiteID: site, ProviderKind: testProvisionerKind})
		}
	}
	return out, nil
}

// chainRendererFake renders a recognizable chain for an address and refuses one that is a URL.
type chainRendererFake struct{}

func (chainRendererFake) RenderBootChain(address string) (provisioningdomain.BootChain, error) {
	address = strings.TrimSpace(address)
	if address == "" || strings.Contains(address, "://") {
		return provisioningdomain.BootChain{}, fmt.Errorf("%w: not a boot server address", provisioningdomain.ErrInvalidBootISO)
	}
	return provisioningdomain.BootChain{
		ChainURL: "http://" + address + "/bios", UEFIChainURL: "http://" + address + "/uefi",
		Content: provisioningdomain.BootISOContent{IPXEScript: "chain " + address + "\n", GRUBConfig: "grub " + address + "\n"},
	}, nil
}

type bootISOBuilderFake struct {
	unavailable error
	buildErr    error
	scripts     map[string]string
	grubConfigs map[string]string
	removed     []string
}

func (b *bootISOBuilderFake) Available() error { return b.unavailable }

func (b *bootISOBuilderFake) Build(_ context.Context, id string, content provisioningdomain.BootISOContent) (provisioningdomain.BootISOArtifact, error) {
	if b.buildErr != nil {
		return provisioningdomain.BootISOArtifact{}, b.buildErr
	}
	b.scripts[id] = content.IPXEScript
	b.grubConfigs[id] = content.GRUBConfig
	return provisioningdomain.BootISOArtifact{SizeBytes: 1024, SHA256: "abc", IPXEVersion: "v2.0.0"}, nil
}

func (b *bootISOBuilderFake) Remove(id string) error {
	b.removed = append(b.removed, id)
	return nil
}

func (b *bootISOBuilderFake) URL(id string) string {
	return "http://192.0.2.1/boot-media/ipxe/" + id + "/swallow-ipxe.iso"
}

type bootISOUsageFake map[string]int

func (u bootISOUsageFake) CountEnabledUsing(_ context.Context, id string) (int, error) {
	return u[id], nil
}

// CountMountsHolding counts under a key of its own, so a test can hold an ISO by a mount alone.
func (u bootISOUsageFake) CountMountsHolding(_ context.Context, id string) (int, error) {
	return u["mounts:"+id], nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

type bootISOFixture struct {
	service *BootISOService
	repo    *bootISORepoFake
	builder *bootISOBuilderFake
	usage   bootISOUsageFake
}

func newBootISOFixture() *bootISOFixture {
	f := &bootISOFixture{
		repo:    &bootISORepoFake{isos: map[string]*provisioningdomain.BootISO{}},
		builder: &bootISOBuilderFake{scripts: map[string]string{}, grubConfigs: map[string]string{}},
		usage:   bootISOUsageFake{},
	}
	f.service = NewBootISOService(f.repo, bootISOIntegrationsFake{"maas-south": "site-south", "maas-taipei": "site-taipei"}, f.builder, f.usage,
		provisioningdomain.BootChainRenderers{testProvisionerKind: chainRendererFake{}})
	ids := []string{"iso-1", "iso-2", "iso-3"}
	f.service.newID = func() string {
		id := ids[0]
		ids = ids[1:]
		return id
	}
	return f
}

// A build renders the provisioner's chain for the address, stores the record only after the file
// exists, and reports the Integration's Site and the served URL.
func TestCreateBootISORendersTheProvisionersChain(t *testing.T) {
	f := newBootISOFixture()
	item, err := f.service.Create(context.Background(), CreateBootISOInput{
		Name: " south-rack ", IntegrationID: "maas-south", RackAddress: "10.1.0.5", CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("Create error = %v", err)
	}
	if item.ID != "iso-1" || item.Name != "south-rack" || item.SiteID != "site-south" || item.ChainURL != "http://10.1.0.5/bios" {
		t.Errorf("item = %+v", item)
	}
	if item.URL != "http://192.0.2.1/boot-media/ipxe/iso-1/swallow-ipxe.iso" || item.IPXEVersion != "v2.0.0" || item.CreatedBy != "admin" {
		t.Errorf("item = %+v, want the served URL, iPXE version and creator", item)
	}
	if script := f.builder.scripts["iso-1"]; script != "chain 10.1.0.5\n" || script != item.Script {
		t.Errorf("built script = %q, want the rendered script stored", script)
	}
	if config := f.builder.grubConfigs["iso-1"]; config != "grub 10.1.0.5\n" || config != item.GRUBConfig {
		t.Errorf("built GRUB configuration = %q, want the rendered UEFI configuration stored", config)
	}
	if item.UEFIChainURL != "http://10.1.0.5/uefi" || item.RebuiltAt != "" {
		t.Errorf("item = %+v, want the UEFI chain URL and no rebuild", item)
	}
	if _, ok := f.repo.isos["iso-1"]; !ok {
		t.Error("the Boot ISO was not stored")
	}
}

// Nothing is built for invalid input, an unknown provisioner, an unavailable builder, or a taken
// name; a failed build stores nothing.
func TestCreateBootISORejections(t *testing.T) {
	cases := []struct {
		name  string
		input CreateBootISOInput
		setup func(*bootISOFixture)
		want  error
	}{
		{name: "blank name", input: CreateBootISOInput{Name: " ", IntegrationID: "maas-south", RackAddress: "10.1.0.5"}, want: provisioningdomain.ErrInvalidBootISO},
		{name: "rack URL instead of address", input: CreateBootISOInput{Name: "a", IntegrationID: "maas-south", RackAddress: "http://10.1.0.5:5240/MAAS"}, want: provisioningdomain.ErrInvalidBootISO},
		{name: "no provisioner", input: CreateBootISOInput{Name: "a", RackAddress: "10.1.0.5"}, want: provisioningdomain.ErrInvalidBootISO},
		{name: "not a provisioner", input: CreateBootISOInput{Name: "a", IntegrationID: "netbox", RackAddress: "10.1.0.5"}, want: provisioningdomain.ErrIntegrationNotProvisioner},
		{
			name: "builder unavailable", input: CreateBootISOInput{Name: "a", IntegrationID: "maas-south", RackAddress: "10.1.0.5"},
			setup: func(f *bootISOFixture) { f.builder.unavailable = provisioningdomain.ErrBootISOBuilderUnavailable },
			want:  provisioningdomain.ErrBootISOBuilderUnavailable,
		},
		{
			name: "name taken in the provisioner", input: CreateBootISOInput{Name: "South-Rack", IntegrationID: "maas-south", RackAddress: "10.1.0.5"},
			setup: func(f *bootISOFixture) {
				f.repo.isos["old"] = &provisioningdomain.BootISO{ID: "old", Name: "south-rack", IntegrationID: "maas-south"}
			},
			want: provisioningdomain.ErrBootISONameTaken,
		},
		{
			name: "build failed", input: CreateBootISOInput{Name: "a", IntegrationID: "maas-south", RackAddress: "10.1.0.5"},
			setup: func(f *bootISOFixture) { f.builder.buildErr = provisioningdomain.ErrBootISOBuildFailed },
			want:  provisioningdomain.ErrBootISOBuildFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newBootISOFixture()
			if tc.setup != nil {
				tc.setup(f)
			}
			before := len(f.repo.isos)
			if _, err := f.service.Create(context.Background(), tc.input); !errors.Is(err, tc.want) {
				t.Fatalf("Create error = %v, want %v", err, tc.want)
			}
			if len(f.builder.scripts) != 0 || len(f.repo.isos) != before {
				t.Errorf("built %v, stored %d records; want nothing built or stored", f.builder.scripts, len(f.repo.isos)-before)
			}
		})
	}
}

// The same name in another provisioner is allowed; a record that cannot be stored (a race on the
// unique index) removes the built file.
func TestCreateBootISONameScopeAndStoreFailure(t *testing.T) {
	f := newBootISOFixture()
	f.repo.isos["old"] = &provisioningdomain.BootISO{ID: "old", Name: "rack", IntegrationID: "maas-taipei"}
	if _, err := f.service.Create(context.Background(), CreateBootISOInput{Name: "rack", IntegrationID: "maas-south", RackAddress: "10.1.0.5"}); err != nil {
		t.Fatalf("Create in another provisioner error = %v", err)
	}

	f.repo.createErr = provisioningdomain.ErrBootISONameTaken
	if _, err := f.service.Create(context.Background(), CreateBootISOInput{Name: "racer", IntegrationID: "maas-south", RackAddress: "10.1.0.5"}); !errors.Is(err, provisioningdomain.ErrBootISONameTaken) {
		t.Fatalf("Create error = %v, want ErrBootISONameTaken", err)
	}
	if want := []string{"iso-2"}; !equalStringList(f.builder.removed, want) {
		t.Errorf("removed = %v, want the unrecorded build %v", f.builder.removed, want)
	}
}

// The list reports the builder's state even when nothing can be built, narrows by Site and
// provisioner, and counts the Servers using each ISO.
func TestListBootISOs(t *testing.T) {
	f := newBootISOFixture()
	f.repo.isos["a"] = &provisioningdomain.BootISO{ID: "a", Name: "a", IntegrationID: "maas-south"}
	f.repo.isos["b"] = &provisioningdomain.BootISO{ID: "b", Name: "b", IntegrationID: "maas-taipei"}
	f.usage["a"] = 2
	f.builder.unavailable = errors.New("boot ISO builder unavailable: xorriso is not installed")

	list, err := f.service.List(context.Background(), "site-south", "")
	if err != nil {
		t.Fatalf("List error = %v", err)
	}
	if list.Builder.Available || !strings.Contains(list.Builder.Reason, "xorriso") {
		t.Errorf("builder = %+v, want unavailable with the reason", list.Builder)
	}
	if len(list.Items) != 1 || list.Items[0].ID != "a" || list.Items[0].SiteID != "site-south" || list.Items[0].InUseBy != 2 {
		t.Errorf("items = %+v, want only a, in the South Site, used by 2", list.Items)
	}

	list, err = f.service.List(context.Background(), "site-south", "maas-taipei")
	if err != nil || len(list.Items) != 0 {
		t.Errorf("List(South Site, Taipei provisioner) = %+v, %v; want none", list, err)
	}
	list, err = f.service.List(context.Background(), "", "")
	if err != nil || len(list.Items) != 2 {
		t.Errorf("List() = %+v, %v; want both", list, err)
	}
}

// An ISO without a GRUB reads as needing a rebuild even when it recorded a UEFI URL (rebuilt while
// the UEFI path still went through iPXE); a rebuild renders both current templates for its stored
// rack, replaces the file under the same id, and keeps the identity and creation facts.
func TestRebuildBootISO(t *testing.T) {
	f := newBootISOFixture()
	created := time.Date(2026, 10, 5, 1, 20, 0, 0, time.UTC)
	f.repo.isos["iso-old"] = &provisioningdomain.BootISO{
		ID: "iso-old", Name: "south-rack", IntegrationID: "maas-south", RackAddress: "10.1.0.5:8080",
		ChainURL: "http://10.1.0.5:8080/ipxe.cfg", UEFIChainURL: "http://10.1.0.5:8080/grubx64.efi",
		Script: "#!ipxe\nchain old\n", IPXEVersion: "v1.21.1", CreatedAt: created, CreatedBy: "admin",
	}
	if before, err := f.service.Get(context.Background(), "iso-old"); err != nil || before.UEFIChainURL != "" {
		t.Errorf("Get before the rebuild = %+v, %v; want no UEFI chain URL without a GRUB", before, err)
	}
	f.usage["iso-old"] = 2
	rebuiltAt := time.Date(2026, 10, 13, 1, 40, 0, 0, time.UTC)
	f.service.now = func() time.Time { return rebuiltAt }

	item, err := f.service.Rebuild(context.Background(), "iso-old", "operator")
	if err != nil {
		t.Fatalf("Rebuild error = %v", err)
	}
	script := f.builder.scripts["iso-old"]
	if script != "chain 10.1.0.5:8080\n" || script != item.Script {
		t.Errorf("rebuilt script = %q, want the current rendering for the stored address", script)
	}
	if config := f.builder.grubConfigs["iso-old"]; config != "grub 10.1.0.5:8080\n" || config != item.GRUBConfig {
		t.Errorf("rebuilt GRUB configuration = %q, want the current rendering for the stored address", config)
	}
	if item.ID != "iso-old" || item.Name != "south-rack" || item.UEFIChainURL != "http://10.1.0.5:8080/uefi" ||
		item.IPXEVersion != "v2.0.0" || item.InUseBy != 2 || item.SiteID != "site-south" {
		t.Errorf("item = %+v, want the same ISO with the new script and artifact", item)
	}
	if item.RebuiltBy != "operator" || item.RebuiltAt != "2026-10-13T01:40:00Z" || item.CreatedBy != "admin" || item.CreatedAt != "2026-10-05T01:20:00Z" {
		t.Errorf("item = %+v, want the rebuild recorded beside the original creation", item)
	}
	if stored := f.repo.isos["iso-old"]; stored.Script != script || !stored.CreatedAt.Equal(created) {
		t.Errorf("stored = %+v, want the rebuild stored and the creation kept", stored)
	}
	if len(f.builder.removed) != 0 {
		t.Errorf("removed = %v, a rebuild must not remove the file", f.builder.removed)
	}
}

// A rebuild that cannot build leaves the record as it was.
func TestRebuildBootISORefusals(t *testing.T) {
	if _, err := newBootISOFixture().service.Rebuild(context.Background(), "missing", "operator"); !errors.Is(err, provisioningdomain.ErrBootISONotFound) {
		t.Errorf("Rebuild of an unknown ISO error = %v, want ErrBootISONotFound", err)
	}
	for name, setup := range map[string]func(*bootISOFixture){
		"builder unavailable": func(f *bootISOFixture) { f.builder.unavailable = provisioningdomain.ErrBootISOBuilderUnavailable },
		"build failed":        func(f *bootISOFixture) { f.builder.buildErr = provisioningdomain.ErrBootISOBuildFailed },
	} {
		t.Run(name, func(t *testing.T) {
			f := newBootISOFixture()
			f.repo.isos["iso-old"] = &provisioningdomain.BootISO{ID: "iso-old", Name: "a", IntegrationID: "maas-south", RackAddress: "10.1.0.5", Script: "old"}
			setup(f)
			if _, err := f.service.Rebuild(context.Background(), "iso-old", "operator"); err == nil {
				t.Fatal("Rebuild succeeded, want an error")
			}
			if stored := f.repo.isos["iso-old"]; stored.Script != "old" || stored.RebuiltBy != "" {
				t.Errorf("stored = %+v, want the record unchanged", stored)
			}
		})
	}
}

// Deleting an ISO that enabled Boot Media or a mount uses is refused and keeps the file.
func TestDeleteBootISO(t *testing.T) {
	f := newBootISOFixture()
	f.repo.isos["a"] = &provisioningdomain.BootISO{ID: "a", Name: "a", IntegrationID: "maas-south"}
	f.usage["a"] = 1
	if err := f.service.Delete(context.Background(), "a"); !errors.Is(err, provisioningdomain.ErrBootISOInUse) {
		t.Fatalf("Delete in use error = %v, want ErrBootISOInUse", err)
	}
	if _, ok := f.repo.isos["a"]; !ok || len(f.builder.removed) != 0 {
		t.Fatal("an in-use Boot ISO was deleted")
	}

	// A machine that was booted from it and has no Server yet still needs the file.
	f.usage["a"], f.usage["mounts:a"] = 0, 1
	if err := f.service.Delete(context.Background(), "a"); !errors.Is(err, provisioningdomain.ErrBootISOInUse) {
		t.Fatalf("Delete of an ISO a mount holds error = %v, want ErrBootISOInUse", err)
	}
	if _, ok := f.repo.isos["a"]; !ok || len(f.builder.removed) != 0 {
		t.Fatal("a Boot ISO a mount holds was deleted")
	}

	f.usage["mounts:a"] = 0
	if err := f.service.Delete(context.Background(), "a"); err != nil {
		t.Fatalf("Delete error = %v", err)
	}
	if _, ok := f.repo.isos["a"]; ok || !equalStringList(f.builder.removed, []string{"a"}) {
		t.Errorf("record kept = %v, removed = %v; want both gone", ok, f.builder.removed)
	}
	if err := f.service.Delete(context.Background(), "a"); !errors.Is(err, provisioningdomain.ErrBootISONotFound) {
		t.Errorf("Delete again error = %v, want ErrBootISONotFound", err)
	}
}

func equalStringList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
