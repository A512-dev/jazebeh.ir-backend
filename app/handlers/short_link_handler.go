package handlers

import (
	"context"
	"time"

	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/gofiber/fiber/v3"
)

// ShortLinkHandlerInterface defines contract for public short link visit
type ShortLinkHandlerInterface interface {
	Visit(c fiber.Ctx) error
}

type ShortLinkHandler struct {
	flow businessflow.ShortLinkVisitFlow
}

func NewShortLinkHandler(flow businessflow.ShortLinkVisitFlow) ShortLinkHandlerInterface {
	return &ShortLinkHandler{flow: flow}
}

// Visit resolves short link and redirects
// @Summary Visit Short Link
// @Tags ShortLinks
// @Produce json
// @Param uid path string true "Short link UID"
// @Success 200 {string} string "Empty response for automated traffic"
// @Success 302 {string} string "Redirect"
// @Failure 404 {object} any
// @Failure 500 {object} any
// @Router /s/{uid} [get]
func (h *ShortLinkHandler) Visit(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	uid := c.Params("uid")
	logFields := map[string]any{
		"request_id": c.Get("X-Request-ID"),
		"host":       c.Host(),
		"uid":        uid,
	}
	if uid == "" {
		utils.LogShortLinkEvent("warning", "short_link_invalid_uid", logFields)
		return c.Status(fiber.StatusBadRequest).SendString("invalid short link")
	}
	ua := c.Get("User-Agent")
	ip := c.IP()

	ctx, cancel := h.createRequestContextWithTimeout(c, c.Path(), 10*time.Second)
	defer cancel()
	link, err := h.flow.Visit(ctx, uid, &ua, &ip)
	if err != nil {
		if businessflow.IsShortLinkNotFound(err) {
			utils.LogShortLinkEvent("warning", "short_link_not_found", logFields)
			return c.Status(fiber.StatusNotFound).SendString("not found")
		}
		logFields["error"] = err.Error()
		utils.LogShortLinkEvent("error", "short_link_lookup_failed", logFields)
		return c.Status(fiber.StatusInternalServerError).SendString("internal error")
	}
	// Track automated visits normally, but do not expose the destination to preview clients.
	if utils.IsAutomatedShortLinkRequest(ua, ip) {
		return c.Status(fiber.StatusOK).Send(nil)
	}
	if err := c.Redirect().Status(fiber.StatusFound).To(link); err != nil {
		logFields["error"] = err.Error()
		utils.LogShortLinkEvent("error", "short_link_redirect_response_failed", logFields)
		return err
	}
	return nil
}

func (h *ShortLinkHandler) createRequestContextWithTimeout(
	c fiber.Ctx,
	endpoint string,
	timeout time.Duration,
) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	ctx = context.WithValue(ctx, utils.RequestIDKey, c.Get("X-Request-ID"))
	ctx = context.WithValue(ctx, utils.UserAgentKey, c.Get("User-Agent"))
	ctx = context.WithValue(ctx, utils.IPAddressKey, c.IP())
	ctx = context.WithValue(ctx, utils.EndpointKey, endpoint)
	ctx = context.WithValue(ctx, utils.TimeoutKey, timeout)
	ctx = context.WithValue(ctx, utils.CancelFuncKey, cancel)
	return ctx, cancel
}
