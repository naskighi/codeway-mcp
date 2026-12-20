package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	if compareVersions("0.1.0", "0.2.0") >= 0 {
		t.Fatalf("expected 0.1.0 < 0.2.0")
	}
	if compareVersions("0.2.3", "0.2.3") != 0 {
		t.Fatalf("expected 0.2.3 == 0.2.3")
	}
	if compareVersions("1.0.0", "0.9.9") <= 0 {
		t.Fatalf("expected 1.0.0 > 0.9.9")
	}
}

func TestDownloadUpdate_VerifiesSHA256Checksum(t *testing.T) {
	payload := []byte("fake-binary-payload-v1")
	sum := sha256.Sum256(payload)
	goodHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			_, _ = w.Write(payload)
		case "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  codeway-mcp-windows-amd64.exe\n", goodHex)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Valid checksum succeeds
	p, err := DownloadUpdate(context.Background(), &UpdateInfo{
		DownloadURL: srv.URL + "/bin",
		ChecksumURL: srv.URL + "/checksums.txt",
		AssetName:   "codeway-mcp-windows-amd64.exe",
	}, nil)
	if err != nil {
		t.Fatalf("expected valid checksum download to succeed, got: %v", err)
	}
	_ = os.Remove(p)

	// 2. Mismatched checksum fails and cleans up temp file
	pBad, err := DownloadUpdate(context.Background(), &UpdateInfo{
		DownloadURL:    srv.URL + "/bin",
		ExpectedSHA256: strings.Repeat("0", 64),
		AssetName:      "codeway-mcp-windows-amd64.exe",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		if pBad != "" {
			_ = os.Remove(pBad)
		}
		t.Fatalf("expected checksum mismatch error, got: %v", err)
	}

	// 3. Missing checksum fails closed (never installs unverified binary)
	pNoSum, err := DownloadUpdate(context.Background(), &UpdateInfo{
		DownloadURL: srv.URL + "/bin",
		AssetName:   "codeway-mcp-windows-amd64.exe",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum verification required") {
		if pNoSum != "" {
			_ = os.Remove(pNoSum)
		}
		t.Fatalf("expected checksum verification required error, got: %v", err)
	}
}
