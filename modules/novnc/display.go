package novnc

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/izetmolla/containerws/models"
	"github.com/izetmolla/containerws/modules/vncnovnc/install/adduser"
)

type displayTuneBody struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	DPI    int     `json:"dpi"`
	Scale  float64 `json:"scale"`
}

func (cc *Controller) tuneDisplay(ctx fiber.Ctx, session *models.VncSession) error {
	if ctx.Method() != fiber.MethodPost {
		return fiber.NewError(fiber.StatusMethodNotAllowed, "POST required")
	}
	username := ""
	if session != nil {
		username = strings.TrimSpace(session.User.Username)
	}
	if username == "" {
		return fiber.NewError(fiber.StatusBadRequest, "linux username missing")
	}

	var body displayTuneBody
	_ = ctx.Bind().Body(&body)
	// Keep a normal desktop density. Higher DPI made the VNC panel text
	// larger than the taskbar and pushed the dock below the screen.
	dpi := 96
	scale := 1.0
	if err := adduser.TuneDesktop(username, dpi, scale); err != nil {
		return fiber.NewError(fiber.StatusBadGateway, err.Error())
	}
	return ctx.JSON(fiber.Map{"ok": true, "dpi": dpi, "scale": scale})
}
