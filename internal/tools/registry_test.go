package tools_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tools"
)

func openTestToolsService(t *testing.T) (*tools.Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_600_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "tools.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	return tools.NewService(st), ctx
}

func TestP13_04AndToolReviewLifecycleVersionInvalidationAndBounds(t *testing.T) {
	svc, ctx := openTestToolsService(t)
	sha1 := strings.Repeat("a", 64)
	sha2 := strings.Repeat("b", 64)

	// 1. Webpage install snippet must NEVER be treated as installation consent.
	if _, err := svc.ProposeTool(ctx, tools.ProposeToolInput{
		Owner:                 "ajay",
		Name:                  "ocr-helper",
		Version:               "1.0.0",
		Publisher:             "Example",
		License:               "MIT",
		Arch:                  "x86_64",
		SHA256:                sha1,
		AllowedDirs:           []string{"/tmp/friday-jobs"},
		TimeoutMs:             5000,
		VerifyCmd:             "ocr-helper --version",
		UninstallInstructions: "rm -rf /opt/ocr-helper",
		InstallScope:          "host",
		SmokeTested:           true,
		NoHostCredentials:     true,
		FromUntrustedWeb:      true,
	}); !errors.Is(err, tools.ErrWebConsentForbidden) {
		t.Fatalf("expected ErrWebConsentForbidden for webpage snippet, got %v", err)
	}

	// 2. Propose host package after credential-free isolated smoke test -> starts pending_review.
	proposed, err := svc.ProposeTool(ctx, tools.ProposeToolInput{
		Owner:                 "ajay",
		ToolID:                "TOOL-OCR-1",
		Name:                  "tesseract-ocr",
		Version:               "5.3.4",
		Publisher:             "Debian Official",
		License:               "Apache-2.0",
		Arch:                  "x86_64",
		SHA256:                sha1,
		InputsSchemaJSON:      `{"type":"object","required":["image"]}`,
		AllowedDirs:           []string{"/tmp/friday-jobs"},
		TimeoutMs:             10000,
		VerifyCmd:             "tesseract --version",
		UninstallInstructions: "apt-get remove -y tesseract-ocr",
		InstallScope:          "host",
		SmokeTested:           true,
		NoHostCredentials:     true,
	})
	if err != nil {
		t.Fatalf("ProposeTool failed: %v", err)
	}
	if proposed.Status != "pending_review" {
		t.Fatalf("expected pending_review, got %s", proposed.Status)
	}

	// P13-04: Attempting host install BEFORE exact authorization MUST fail closed.
	if _, err := svc.AuthorizeExecution(ctx, "ajay", "TOOL-OCR-1", "/tmp/friday-jobs/in.png", true); !errors.Is(err, tools.ErrHostApprovalRequired) {
		t.Fatalf("expected ErrHostApprovalRequired before owner approval, got %v", err)
	}

	// Wrong digest approval fails closed.
	if _, err := svc.ApproveTool(ctx, "ajay", "TOOL-OCR-1", "deadbeef"); !errors.Is(err, tools.ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch for bad approval digest, got %v", err)
	}

	// Exact owner approval unlocks scoped execution inside allowed_dirs only.
	approved, err := svc.ApproveTool(ctx, "ajay", "TOOL-OCR-1", proposed.ReviewDigest)
	if err != nil {
		t.Fatalf("ApproveTool failed: %v", err)
	}
	if approved.Status != "approved" {
		t.Fatalf("expected approved status, got %s", approved.Status)
	}
	if _, err := svc.AuthorizeExecution(ctx, "ajay", "TOOL-OCR-1", "/tmp/friday-jobs/page1.png", true); err != nil {
		t.Fatalf("expected allowed path inside scope to succeed: %v", err)
	}
	if _, err := svc.AuthorizeExecution(ctx, "ajay", "TOOL-OCR-1", "/etc/shadow", true); !errors.Is(err, tools.ErrDirectoryOutOfBounds) {
		t.Fatalf("expected ErrDirectoryOutOfBounds outside allowed_dirs, got %v", err)
	}

	// New version invalidates old review immediately until newly approved.
	upgraded, err := svc.ProposeTool(ctx, tools.ProposeToolInput{
		Owner:                 "ajay",
		ToolID:                "TOOL-OCR-1",
		Name:                  "tesseract-ocr",
		Version:               "5.4.0",
		Publisher:             "Debian Official",
		License:               "Apache-2.0",
		Arch:                  "x86_64",
		SHA256:                sha2,
		InputsSchemaJSON:      `{"type":"object","required":["image"]}`,
		AllowedDirs:           []string{"/tmp/friday-jobs"},
		TimeoutMs:             10000,
		VerifyCmd:             "tesseract --version",
		UninstallInstructions: "apt-get remove -y tesseract-ocr",
		InstallScope:          "host",
		SmokeTested:           true,
		NoHostCredentials:     true,
	})
	if err != nil {
		t.Fatalf("upgrade ProposeTool failed: %v", err)
	}
	if upgraded.Status != "pending_review" || upgraded.ApprovedDigest != "" {
		t.Fatalf("expected upgraded tool to reset to pending_review, got status=%s digest=%s", upgraded.Status, upgraded.ApprovedDigest)
	}
	if _, err := svc.AuthorizeExecution(ctx, "ajay", "TOOL-OCR-1", "/tmp/friday-jobs/page1.png", true); !errors.Is(err, tools.ErrHostApprovalRequired) {
		t.Fatalf("expected execution blocked after version upgrade invalidated review, got %v", err)
	}

	// Uninstall / revoke works cleanly.
	revoked, err := svc.RevokeTool(ctx, "ajay", "TOOL-OCR-1")
	if err != nil || revoked.Status != "revoked" {
		t.Fatalf("expected revoked status, got %v %v", revoked, err)
	}
}
