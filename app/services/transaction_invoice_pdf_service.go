package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const transactionInvoicePDFRenderLimit = 1

type legacyBlockedURLParams struct {
	URLs []string `json:"urls,omitempty"`
}

var setBlockedURLsLegacy = cdp.Command[legacyBlockedURLParams, cdp.Empty]{Method: network.CommandSetBlockedURLs}

// TransactionInvoicePDFRenderer converts an authorized saved invoice snapshot
// to PDF bytes.
type TransactionInvoicePDFRenderer interface {
	Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse) ([]byte, error)
}

// TransactionInvoicePDFService renders invoice HTML with an isolated
// headless Chromium process for each job.
type TransactionInvoicePDFService struct {
	executablePath string
	slots          chan struct{}
	lifecycleCtx   context.Context
	cancel         context.CancelFunc
	closeOnce      sync.Once
}

var _ TransactionInvoicePDFRenderer = (*TransactionInvoicePDFService)(nil)

// NewTransactionInvoicePDFService validates the Chromium executable and the
// embedded invoice template resources. An empty path uses CHROMIUM_EXECUTABLE,
// then searches common executable names on PATH.
func NewTransactionInvoicePDFService(executablePath string) (*TransactionInvoicePDFService, error) {
	resolvedPath, err := resolveChromiumExecutable(executablePath)
	if err != nil {
		return nil, err
	}
	if _, err := invoiceresources.RenderHTML(&dto.TransactionInvoiceResponse{}); err != nil {
		return nil, fmt.Errorf("validate embedded invoice resources: %w", err)
	}
	if err := validateChromiumLaunch(resolvedPath); err != nil {
		return nil, fmt.Errorf("validate Chromium runtime: %w", err)
	}
	lifecycleCtx, cancel := context.WithCancel(context.Background())
	return &TransactionInvoicePDFService{
		executablePath: resolvedPath,
		slots:          make(chan struct{}, transactionInvoicePDFRenderLimit),
		lifecycleCtx:   lifecycleCtx,
		cancel:         cancel,
	}, nil
}

func chromiumExecAllocatorOptions(executablePath string) []chromedp.ExecAllocatorOption {
	return append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(executablePath),
		// The API container supplies process isolation; Chromium's own sandbox
		// cannot initialize under the target container security settings.
		chromedp.Flag("no-sandbox", true),
	)
}

func validateChromiumLaunch(executablePath string) error {
	validationCtx, cancelValidation := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelValidation()
	allocatorCtx, cancelAllocator := chromedp.NewExecAllocator(validationCtx, chromiumExecAllocatorOptions(executablePath)...)
	defer cancelAllocator()
	browserCtx, cancelBrowser := chromedp.NewContext(allocatorCtx)
	defer cancelBrowser()
	if _, err := chromedp.Run(browserCtx, chromedp.Navigate("about:blank")); err != nil {
		return err
	}
	return nil
}

func resolveChromiumExecutable(executablePath string) (string, error) {
	if strings.TrimSpace(executablePath) == "" {
		executablePath = strings.TrimSpace(os.Getenv("CHROMIUM_EXECUTABLE"))
	}
	if executablePath == "" {
		for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome"} {
			if resolved, err := exec.LookPath(candidate); err == nil {
				executablePath = resolved
				break
			}
		}
	}
	if executablePath == "" {
		return "", errors.New("Chromium executable is not configured or available on PATH")
	}
	resolvedPath, err := exec.LookPath(executablePath)
	if err != nil {
		return "", fmt.Errorf("find Chromium executable: %w", err)
	}
	info, err := os.Stat(resolvedPath)
	if err != nil {
		return "", fmt.Errorf("inspect Chromium executable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", errors.New("Chromium executable must be a regular executable file")
	}
	return resolvedPath, nil
}

// Close prevents new renders and cancels active renders. Each render owns and
// closes its browser, target, allocator, and Chromium temporary profile.
func (s *TransactionInvoicePDFService) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(s.cancel)
	return nil
}

// Render waits for a render slot within ctx's deadline, renders
// only embedded resources, and returns validated PDF bytes.
func (s *TransactionInvoicePDFService) Render(ctx context.Context, invoice *dto.TransactionInvoiceResponse) ([]byte, error) {
	if s == nil {
		return nil, errors.New("transaction invoice PDF renderer is unavailable")
	}
	if ctx == nil {
		return nil, errors.New("render context is required")
	}
	if invoice == nil {
		return nil, errors.New("invoice snapshot is required")
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.lifecycleCtx.Done():
		return nil, errors.New("transaction invoice PDF renderer is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.lifecycleCtx.Err(); err != nil {
		return nil, errors.New("transaction invoice PDF renderer is closed")
	}

	renderCtx, cancelRender := context.WithCancel(ctx)
	stopLifecycleWatch := context.AfterFunc(s.lifecycleCtx, cancelRender)
	defer func() {
		stopLifecycleWatch()
		cancelRender()
	}()

	html, err := invoiceresources.RenderHTML(invoice)
	if err != nil {
		return nil, fmt.Errorf("render invoice template: %w", err)
	}

	allocatorCtx, cancelAllocator := chromedp.NewExecAllocator(renderCtx, chromiumExecAllocatorOptions(s.executablePath)...)
	defer cancelAllocator()
	browserCtx, cancelBrowser := chromedp.NewContext(allocatorCtx)
	defer cancelBrowser()

	if _, err := chromedp.Run(browserCtx, invoicePreparation(
		chromedp.Navigate("about:blank"),
		enablePrivatePagePolicy(),
		setInvoiceDocument(string(html)),
	)); err != nil {
		return nil, fmt.Errorf("prepare invoice page: %w", err)
	}

	assetsReady, err := chromedp.Run(browserCtx, chromedp.Evaluate[bool](
		`(async () => {
			await document.fonts.ready;
			await Promise.all(Array.from(document.images, image => image.decode()));
			return Array.from(document.images).every(image => image.complete && image.naturalWidth > 0)
		})()`,
		chromedp.EvalAwaitPromise,
	))
	if err != nil {
		return nil, fmt.Errorf("wait for invoice fonts and images: %w", err)
	}
	if !assetsReady {
		return nil, errors.New("invoice fonts or images did not finish loading")
	}

	if _, err := chromedp.Run(browserCtx, chromedp.Action[chromedp.Void](func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
		_, err := cdp.Call(ctx, target, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: true})
		return chromedp.Void{}, err
	})); err != nil {
		return nil, fmt.Errorf("disable invoice document JavaScript: %w", err)
	}

	pdf, err := chromedp.Run(browserCtx, chromedp.PrintToPDF(
		chromedp.PDFPaper(chromedp.PaperA4),
		chromedp.PDFLandscape(),
		chromedp.PDFPrintBackground(),
		chromedp.PDFPreferCSSPageSize(),
		chromedp.PDFMargin(0),
	))
	if err != nil {
		return nil, fmt.Errorf("print invoice PDF: %w", err)
	}
	if err := validateTransactionInvoicePDF(pdf); err != nil {
		return nil, err
	}
	return pdf, nil
}

func enablePrivatePagePolicy() chromedp.Action[chromedp.Void] {
	return chromedp.Action[chromedp.Void](func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
		if _, err := cdp.Call(ctx, target, network.Enable, network.EnableParams{}); err != nil {
			return chromedp.Void{}, fmt.Errorf("enable network domain: %w", err)
		}
		_, err := cdp.Call(ctx, target, setBlockedURLsLegacy, legacyBlockedURLParams{
			URLs: []string{"http://*/*", "https://*/*", "ws://*/*", "wss://*/*", "ftp://*/*", "file://*/*"},
		})
		if err != nil {
			return chromedp.Void{}, fmt.Errorf("block non-embedded resources: %w", err)
		}
		return chromedp.Void{}, nil
	})
}

func setInvoiceDocument(markup string) chromedp.Action[chromedp.Void] {
	return chromedp.Action[chromedp.Void](func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
		if _, err := cdp.Call(ctx, target, page.Enable, page.EnableParams{}); err != nil {
			return chromedp.Void{}, fmt.Errorf("enable page domain: %w", err)
		}
		frameTree, err := cdp.Call(ctx, target, page.GetFrameTree, cdp.Empty{})
		if err != nil {
			return chromedp.Void{}, fmt.Errorf("get invoice frame: %w", err)
		}
		_, err = cdp.Call(ctx, target, page.SetDocumentContent, page.SetDocumentContentParams{
			FrameID: frameTree.FrameTree.Frame.ID,
			HTML:    markup,
		})
		if err != nil {
			return chromedp.Void{}, fmt.Errorf("set invoice document: %w", err)
		}
		return chromedp.Void{}, nil
	})
}

func invoicePreparation(actions ...chromedp.Action[chromedp.Void]) chromedp.Action[chromedp.Void] {
	return chromedp.Action[chromedp.Void](func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
		for _, action := range actions {
			if _, err := action(ctx, target); err != nil {
				return chromedp.Void{}, err
			}
		}
		return chromedp.Void{}, nil
	})
}

func validateTransactionInvoicePDF(pdf []byte) error {
	if len(pdf) < 16 || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("%%EOF")) {
		return errors.New("Chromium returned empty or invalid PDF output")
	}
	return nil
}
