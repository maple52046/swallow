package delivery

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/maple52046/swallow/internal/core/server/application"
	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
	"github.com/maple52046/swallow/internal/shared/apierror"
	"github.com/maple52046/swallow/internal/shared/middleware"
)

// BootISOMountHandler serves the mount routes of contract boot-isos.md (decision 047): GET and POST
// /api/v1/provisioning/boot-isos/{id}/mounts. It is admin-only through its route group.
//
// The POST body carries a BMC password. It is passed to the use case and nowhere else: no response,
// error, or log line of this handler repeats any part of the body.
type BootISOMountHandler struct {
	mounts *application.BootISOMountUseCase
}

// NewBootISOMountHandler wires the handler to its use case.
func NewBootISOMountHandler(mounts *application.BootISOMountUseCase) *BootISOMountHandler {
	return &BootISOMountHandler{mounts: mounts}
}

type bootISOMountRequest struct {
	BMCAddress     string `json:"bmcAddress"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	RestartRunning bool   `json:"restartRunning"`
}

type bootISOMountList struct {
	Items []application.BootISOMountItem `json:"items"`
}

// List returns the Boot ISO's mounts of the last 24 hours, newest first.
func (h *BootISOMountHandler) List(c *fiber.Ctx) error {
	mounts, err := h.mounts.List(c.Context(), c.Params("id"))
	if err != nil {
		return respondBootISOMountError(c, err)
	}
	list := bootISOMountList{Items: make([]application.BootISOMountItem, 0, len(mounts))}
	for _, mount := range mounts {
		list.Items = append(list.Items, application.ToBootISOMountItem(mount))
	}
	return c.JSON(list)
}

// Create accepts a mount on one BMC and answers 202 while it continues in the background.
func (h *BootISOMountHandler) Create(c *fiber.Ctx) error {
	var req bootISOMountRequest
	if err := c.BodyParser(&req); err != nil {
		// The parser's error can quote the body, so it is neither returned nor logged.
		return apierror.Respond(c, apierror.New(apierror.CodeValidation, "The request body must be a JSON object."))
	}
	requestedBy := ""
	if principal := middleware.GetPrincipal(c); principal != nil {
		requestedBy = principal.Username
	}
	// The mount outlives the request, whose buffers Fiber reuses, and a route parameter points into
	// them. The decoded body does not.
	mount, err := h.mounts.Start(c.Context(), application.StartBootISOMountInput{
		ISOID: strings.Clone(c.Params("id")), BMCAddress: req.BMCAddress, Username: req.Username, Password: req.Password,
		RestartRunning: req.RestartRunning, RequestedBy: requestedBy,
	})
	if err != nil {
		return respondBootISOMountError(c, err)
	}
	return c.Status(fiber.StatusAccepted).JSON(application.ToBootISOMountItem(*mount))
}

// respondBootISOMountError maps the use case's refusals onto the contract's statuses. Their messages
// are written for the user and carry no credential; anything else is logged and reported as 500.
func respondBootISOMountError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, serverdomain.ErrBootISOUnknown):
		return apierror.Respond(c, apierror.New(apierror.CodeNotFound, "Boot ISO not found."))
	case errors.Is(err, serverdomain.ErrInvalidBootISOMount):
		return apierror.Respond(c, apierror.New(apierror.CodeValidation, err.Error()))
	case errors.Is(err, serverdomain.ErrBootMediaNotConfigured),
		errors.Is(err, serverdomain.ErrBootISOMountRunning),
		errors.Is(err, serverdomain.ErrBootISOMountServerExists),
		errors.Is(err, serverdomain.ErrTooManyBootISOMounts):
		return apierror.Respond(c, apierror.New(apierror.CodeConflict, err.Error()))
	}
	slog.Error("boot ISO mount request failed", "iso_id", c.Params("id"), "error", err)
	return apierror.Respond(c, apierror.New(apierror.CodeInternal, "The Boot ISO mount could not be started."))
}
