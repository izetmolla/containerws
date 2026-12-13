package cfzerotrust

import (
	"github.com/gofiber/fiber/v3"
	"github.com/izetmolla/containerws/config"
	"github.com/izetmolla/containerws/models"
)

type controller struct {
	app *config.AppClients
}

func NewController(app *config.AppClients) *controller {
	return &controller{app: app}
}

// SetupRoutesAPI mounts /api/cfzerotrust/*.
func SetupRoutesAPI(router fiber.Router, appClients *config.AppClients) {
	cc := NewController(appClients)
	StartLANAccessKeeper()
	api := router.Group("/cfzerotrust")
	api.Get("/status", cc.GetStatusAPI)
	api.Post("/install", cc.PostInstallAPI)
	api.Put("/organization", cc.PutOrganizationAPI)
	api.Post("/enroll", cc.PostEnrollAPI)
	api.Post("/enroll/token", cc.PostEnrollTokenAPI)
	api.Post("/enroll/service-token", cc.PostServiceTokenAPI)
	api.Post("/connect", cc.PostConnectAPI)
	api.Post("/disconnect", cc.PostDisconnectAPI)
	api.Put("/targets", cc.PutTargetsAPI)
	api.Post("/probe", cc.PostProbeAPI)
}

func (cc *controller) GetStatusAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data": CollectStatus(cc.app.DB()),
	}))
}

func (cc *controller) PostInstallAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	started := StartInstall()
	return r.Api(c, r.WithStatus(fiber.StatusAccepted), r.WithData(fiber.Map{
		"data": fiber.Map{
			"started": started,
			"install": InstallStatus(),
			"status":  CollectStatus(cc.app.DB()),
		},
		"message": map[bool]string{true: "Cloudflare One Client install started", false: "Install already running or client present"}[started],
	}))
}

type organizationBody struct {
	Organization string `json:"organization"`
}

func (cc *controller) PutOrganizationAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	var body organizationBody
	if err := c.Bind().Body(&body); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest), r.WithErrorCode("INVALID_BODY"))
	}
	org, err := NormalizeTeamName(body.Organization)
	if err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	if err := models.SetOption(cc.app.DB(), models.OptionCfZeroTrustOrganization, org); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	if err := WriteMDM(MDMConfig{Organization: org, AutoConnect: true}); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	_ = RestartDaemon()
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Zero Trust organization saved",
	}))
}

func (cc *controller) PostEnrollAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	org, _, _ := models.GetOption(cc.app.DB(), models.OptionCfZeroTrustOrganization)
	org, err := NormalizeTeamName(org)
	if err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	if err := ValidateTeamReachable(org); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadGateway))
	}
	started, loginURL, err := StartIdentityEnroll(org)
	if err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	return r.Api(c, r.WithStatus(fiber.StatusAccepted), r.WithData(fiber.Map{
		"data": fiber.Map{
			"started":   started,
			"login_url": loginURL,
			"enroll":    EnrollStatus(),
			"status":    CollectStatus(cc.app.DB()),
		},
		"message": "Open the Cloudflare login URL to finish enrollment",
	}))
}

type tokenBody struct {
	Token string `json:"token"`
}

func (cc *controller) PostEnrollTokenAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	org, _, _ := models.GetOption(cc.app.DB(), models.OptionCfZeroTrustOrganization)
	var body tokenBody
	if err := c.Bind().Body(&body); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest), r.WithErrorCode("INVALID_BODY"))
	}
	if err := ApplyRegistrationToken(org, body.Token); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Registration token applied",
	}))
}

type serviceTokenBody struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func (cc *controller) PostServiceTokenAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	org, _, _ := models.GetOption(cc.app.DB(), models.OptionCfZeroTrustOrganization)
	org, err := NormalizeTeamName(org)
	if err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	var body serviceTokenBody
	if err := c.Bind().Body(&body); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest), r.WithErrorCode("INVALID_BODY"))
	}
	if err := EnrollServiceToken(org, body.ClientID, body.ClientSecret); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Service token enrollment started",
	}))
}

func (cc *controller) PostConnectAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	if err := Connect(); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Cloudflare One Client connected",
	}))
}

func (cc *controller) PostDisconnectAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	if err := Disconnect(); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Cloudflare One Client disconnected",
	}))
}

type targetsBody struct {
	Targets []ProbeTarget `json:"targets"`
}

func (cc *controller) PutTargetsAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	var body targetsBody
	if err := c.Bind().Body(&body); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest), r.WithErrorCode("INVALID_BODY"))
	}
	targets, err := NormalizeTargets(body.Targets)
	if err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusBadRequest))
	}
	if err := SaveTargets(cc.app.DB(), targets); err != nil {
		return r.Api(c, r.WithError(err), r.WithStatus(fiber.StatusInternalServerError))
	}
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data":    CollectStatus(cc.app.DB()),
		"message": "Subnet targets saved",
	}))
}

func (cc *controller) PostProbeAPI(c fiber.Ctx) error {
	r := cc.app.Render()
	results := ProbeTargets(LoadTargets(cc.app.DB()))
	return r.Api(c, r.WithStatus(fiber.StatusOK), r.WithData(fiber.Map{
		"data": fiber.Map{
			"results": results,
			"status":  CollectStatus(cc.app.DB()),
		},
		"message": "Subnet probes finished",
	}))
}
