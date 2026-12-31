package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/requestid"

	"github.com/maple52046/swallow/internal/core/server/application"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/shared/apicontract"
	"github.com/maple52046/swallow/internal/shared/apierror"
)

// The mount handler's collaborators: one Boot ISO, no Servers, and a store that keeps what Create
// gave it. The BMC never answers, so an accepted mount stays running until the use case is closed.
type (
	mountISOs     struct{ serverdomain.BootISOResolver }
	mountServers  struct{ serverdomain.ServerRepository }
	mountBMC      struct{ serverdomain.BMCBootController }
	mountRequests struct {
		serverdomain.BootISOMountStore
		created []*serverdomain.BootISOMount
	}
)

func (mountISOs) Resolve(_ context.Context, id string) (*serverdomain.BootISOImage, error) {
	if id != "iso-a" {
		return nil, serverdomain.ErrBootISOUnknown
	}
	return &serverdomain.BootISOImage{ID: "iso-a", IntegrationID: "maas-a", URL: "http://192.0.2.1/boot-media/ipxe/iso-a/swallow-ipxe.iso"}, nil
}

func (mountServers) List(context.Context, serverdomain.ListFilter) (serverdomain.ListResult, error) {
	return serverdomain.ListResult{}, nil
}

func (mountBMC) ReadHost(ctx context.Context, _ serverdomain.BMCEndpoint) (serverdomain.BMCHost, error) {
	<-ctx.Done()
	return serverdomain.BMCHost{}, ctx.Err()
}

func (s *mountRequests) InterruptStale(context.Context, time.Time) error { return nil }
func (s *mountRequests) CountRunning(context.Context) (int, error)       { return 0, nil }
func (s *mountRequests) Update(context.Context, *serverdomain.BootISOMount) error {
	return nil
}

func (s *mountRequests) Create(_ context.Context, mount *serverdomain.BootISOMount) error {
	copied := *mount
	s.created = append(s.created, &copied)
	return nil
}

func (s *mountRequests) ListByISO(context.Context, string, time.Time) ([]*serverdomain.BootISOMount, error) {
	return s.created, nil
}

func mountApp(t *testing.T) *fiber.App {
	t.Helper()
	mounts := application.NewBootISOMountUseCase(&mountRequests{}, mountServers{}, mountBMC{}, mountISOs{})
	t.Cleanup(func() { _ = mounts.Close(context.Background()) })
	handler := NewBootISOMountHandler(mounts)
	app := fiber.New()
	app.Use(apicontract.ResponseValidator(t))
	app.Use(requestid.New())
	app.Get("/api/v1/provisioning/boot-isos/:id/mounts", handler.List)
	app.Post("/api/v1/provisioning/boot-isos/:id/mounts", handler.Create)
	return app
}

func mountRequest(t *testing.T, app *fiber.App, method, isoID, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/provisioning/boot-isos/"+isoID+"/mounts", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return resp.StatusCode, string(data)
}

// A mount is accepted with 202, listed, and never answered with the account it was given.
func TestBootISOMountRoutes(t *testing.T) {
	app := mountApp(t)
	status, body := mountRequest(t, app, http.MethodPost, "iso-a", `{"bmcAddress":"https://10.0.0.5","username":"bmc-admin","password":"hunter2"}`)
	if status != http.StatusAccepted {
		t.Fatalf("POST = %d %s, want 202", status, body)
	}
	var accepted application.BootISOMountItem
	if err := json.Unmarshal([]byte(body), &accepted); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if accepted.BMCAddress != "10.0.0.5" || accepted.Status != "running" || accepted.Phase != "probing" || accepted.ServerID != nil {
		t.Errorf("POST = %+v, want a running mount on 10.0.0.5", accepted)
	}
	listStatus, list := mountRequest(t, app, http.MethodGet, "iso-a", "")
	if listStatus != http.StatusOK || !strings.Contains(list, accepted.ID) {
		t.Errorf("GET = %d %s, want the mount", listStatus, list)
	}
	for _, text := range []string{body, list} {
		if strings.Contains(text, "hunter2") || strings.Contains(text, "bmc-admin") {
			t.Errorf("the response repeats the BMC account: %s", text)
		}
	}
}

func TestBootISOMountRequestRefusals(t *testing.T) {
	app := mountApp(t)
	for name, tc := range map[string]struct {
		isoID, body string
		want        int
	}{
		"malformed body":   {"iso-a", `{"password":"hunter2"`, http.StatusBadRequest},
		"password missing": {"iso-a", `{"bmcAddress":"10.0.0.5","username":"admin"}`, http.StatusBadRequest},
		"plain http":       {"iso-a", `{"bmcAddress":"http://admin:hunter2@10.0.0.5","username":"admin","password":"hunter2"}`, http.StatusBadRequest},
		"unknown Boot ISO": {"iso-b", `{"bmcAddress":"10.0.0.5","username":"admin","password":"hunter2"}`, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := mountRequest(t, app, http.MethodPost, tc.isoID, tc.body)
			if status != tc.want {
				t.Errorf("POST = %d %s, want %d", status, body, tc.want)
			}
			if strings.Contains(body, "hunter2") {
				t.Errorf("the error repeats the password: %s", body)
			}
		})
	}
}

// Each refusal of the use case maps onto the status and code boot-isos.md publishes.
func TestRespondBootISOMountError(t *testing.T) {
	tests := []struct {
		err        error
		wantStatus int
		wantCode   apierror.Code
	}{
		{serverdomain.ErrInvalidBootISOMount, http.StatusBadRequest, apierror.CodeValidation},
		{serverdomain.ErrBootISOUnknown, http.StatusNotFound, apierror.CodeNotFound},
		{fmt.Errorf("%w: no base URL", serverdomain.ErrBootMediaNotConfigured), http.StatusConflict, apierror.CodeConflict},
		{serverdomain.ErrBootISOMountRunning, http.StatusConflict, apierror.CodeConflict},
		{fmt.Errorf("%w (gpu-07)", serverdomain.ErrBootISOMountServerExists), http.StatusConflict, apierror.CodeConflict},
		{serverdomain.ErrTooManyBootISOMounts, http.StatusConflict, apierror.CodeConflict},
		{errors.New("boom"), http.StatusInternalServerError, apierror.CodeInternal},
	}
	for _, tc := range tests {
		t.Run(tc.err.Error(), func(t *testing.T) {
			app := fiber.New()
			app.Use(apicontract.ResponseValidator(t))
			app.Use(requestid.New())
			app.Post("/api/v1/provisioning/boot-isos/:id/mounts", func(c *fiber.Ctx) error { return respondBootISOMountError(c, tc.err) })
			status, body := mountRequest(t, app, http.MethodPost, "iso-a", "{}")
			if status != tc.wantStatus || !strings.Contains(body, string(tc.wantCode)) {
				t.Errorf("respondBootISOMountError(%v) = %d %s, want %d %s", tc.err, status, body, tc.wantStatus, tc.wantCode)
			}
		})
	}
}
