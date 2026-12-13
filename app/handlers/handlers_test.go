package handlers

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestErrorResponseLogsServerErrors(t *testing.T) {
	var logs bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousWriter) })

	app := fiber.New()
	app.Get("/failure", func(c fiber.Ctx) error {
		return errorResponse(
			c,
			fiber.StatusBadGateway,
			"Upstream failed",
			"UPSTREAM_FAILED",
			nil,
			errors.New("upstream unavailable"),
		)
	})

	req := httptest.NewRequest(fiber.MethodGet, "/failure", nil)
	req.Header.Set("X-Request-ID", "request-123")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	if resp.StatusCode != fiber.StatusBadGateway {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusBadGateway)
	}
	if !strings.Contains(string(body), `"code":"UPSTREAM_FAILED"`) {
		t.Fatalf("response body does not contain the error code: %s", body)
	}
	for _, expected := range []string{
		"HTTP server error",
		`method=GET`,
		`path="/failure"`,
		"status=502",
		`request_id="request-123"`,
		`error_code="UPSTREAM_FAILED"`,
		"upstream unavailable",
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("log output does not contain %q: %s", expected, logs.String())
		}
	}
}

func TestErrorResponseDoesNotLogClientErrors(t *testing.T) {
	var logs bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousWriter) })

	app := fiber.New()
	app.Get("/invalid", func(c fiber.Ctx) error {
		return errorResponse(c, fiber.StatusBadRequest, "Invalid request", "INVALID_REQUEST", nil)
	})

	resp, err := app.Test(httptest.NewRequest(fiber.MethodGet, "/invalid", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusBadRequest)
	}
	if logs.Len() != 0 {
		t.Fatalf("client error was logged as a server error: %s", logs.String())
	}
}

func TestErrorResponseLogsResponseWriteErrors(t *testing.T) {
	var logs bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousWriter) })

	app := fiber.New()
	app.Get("/invalid", func(c fiber.Ctx) error {
		return errorResponse(c, fiber.StatusBadRequest, "Invalid request", "INVALID_REQUEST", make(chan int))
	})

	resp, err := app.Test(httptest.NewRequest(fiber.MethodGet, "/invalid", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
	if !strings.Contains(logs.String(), "Failed to write HTTP error response") {
		t.Fatalf("response serialization error was not logged: %s", logs.String())
	}
}
