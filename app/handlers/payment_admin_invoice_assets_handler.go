package handlers

import (
	"io/fs"
	"log"

	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/gofiber/fiber/v3"
)

// GetInvoiceAsset serves only the embedded logo and stamp to authorized admins.
func (h *PaymentAdminHandler) GetInvoiceAsset(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	c.Set("X-Content-Type-Options", "nosniff")

	resourcePath := ""
	switch c.Params("asset") {
	case "logo":
		resourcePath = "invoice_assets/logo.png"
	case "stamp":
		resourcePath = "invoice_assets/stamp.png"
	default:
		return h.ErrorResponse(c, fiber.StatusNotFound, "Invoice asset not found", "NOT_FOUND", nil)
	}

	asset, err := fs.ReadFile(invoiceresources.Files(), resourcePath)
	if err != nil {
		log.Printf("Failed to read embedded invoice asset name=%s: %v", c.Params("asset"), err)
		return h.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to retrieve invoice asset", "INTERNAL_SERVER_ERROR", nil)
	}
	c.Set("Content-Type", "image/png")
	return c.Status(fiber.StatusOK).Send(asset)
}
