// Package updater implements self-update functionality by checking GitHub releases.
package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const maxUpdateBytes = 256 << 20 // 256 MiB safety cap for downloads and tar extraction

// Version is set at build time via ldflags.
var Version = "dev"

const (
	repoOwner      = "naskighi"
	repoName       = "codeway-mcp"
	releaseAPIURL  = "https://api.github.com/repos/" + repoOwner + "/" + repoName + "/releases/latest"
	downloadURLFmt = "https://github.com/" + repoOwner + "/" + repoName + "/releases/download/%s/%s"
)

// ReleaseInfo contains information about a GitHub release.
type ReleaseInfo struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"published_at"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Assets      []Asset   `json:"assets"`
}

// Asset represents a release asset.
type Asset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// UpdateInfo contains the result of an update check.
type UpdateInfo struct {
	CurrentVersion   string    `json:"currentVersion"`
	LatestVersion    string    `json:"latestVersion"`
	UpdateAvailable  bool      `json:"updateAvailable"`
	ReleaseNotes     string    `json:"releaseNotes,omitempty"`
	ReleaseURL       string    `json:"releaseUrl,omitempty"`
	PublishedAt      time.Time `json:"publishedAt,omitempty"`
	DownloadURL      string    `json:"downloadUrl,omitempty"`
	ChecksumURL      string    `json:"checksumUrl,omitempty"`
	ExpectedSHA256   string    `json:"expectedSha256,omitempty"`
	AssetName        string    `json:"assetName,omitempty"`
	AssetSize        int64     `json:"assetSize,omitempty"`
}

// CheckForUpdate queries GitHub for the latest release and compares with current version.
func CheckForUpdate(ctx context.Context) (*UpdateInfo, error) {
	release, err := fetchLatestRelease(ctx)
	if err != nil {
		return nil, err
	}

	isDev := strings.EqualFold(strings.TrimSpace(Version), "dev")
	current := normalizeVersion(Version)
	latest := normalizeVersion(release.TagName)

	info := &UpdateInfo{
		CurrentVersion:  Version,
		LatestVersion:   release.TagName,
		UpdateAvailable: !isDev && compareVersions(current, latest) < 0,
		ReleaseNotes:    release.Body,
		ReleaseURL:      release.HTMLURL,
		PublishedAt:     release.PublishedAt,
	}

	// Find the appropriate asset and optional checksum file for this platform
	assetName := getAssetName()
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			info.DownloadURL = asset.BrowserDownloadURL
			info.AssetName = asset.Name
			info.AssetSize = asset.Size
		} else if asset.Name == "checksums.txt" || asset.Name == "SHA256SUMS" {
			info.ChecksumURL = asset.BrowserDownloadURL
		}
	}

	return info, nil
}

// DownloadUpdate downloads the latest release binary to a temporary location.
// Returns the path to the downloaded file.
func DownloadUpdate(ctx context.Context, info *UpdateInfo, progressFn func(downloaded, total int64)) (string, error) {
	if info.DownloadURL == "" {
		return "", fmt.Errorf("no download URL available for this platform")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "codeway-mcp/"+Version)

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}

	// Create temp file
	tmpDir := os.TempDir()
	tmpFile, err := os.CreateTemp(tmpDir, "codeway-mcp-update-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	// Download with progress and SHA-256 calculation
	var downloaded int64
	total := resp.ContentLength
	buf := make([]byte, 32*1024)
	hasher := sha256.New()
	limitedBody := io.LimitReader(resp.Body, maxUpdateBytes+1)

	for {
		n, readErr := limitedBody.Read(buf)
		if n > 0 {
			if downloaded+int64(n) > maxUpdateBytes {
				tmpFile.Close()
				os.Remove(tmpPath)
				return "", fmt.Errorf("download exceeds maximum allowed size (%d bytes)", maxUpdateBytes)
			}
			if _, writeErr := tmpFile.Write(buf[:n]); writeErr != nil {
				tmpFile.Close()
				os.Remove(tmpPath)
				return "", fmt.Errorf("failed to write: %w", writeErr)
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			if progressFn != nil {
				progressFn(downloaded, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			tmpFile.Close()
			os.Remove(tmpPath)
			return "", fmt.Errorf("download interrupted: %w", readErr)
		}
	}

	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath)
		return "", err
	}

	expectedHex := strings.TrimSpace(strings.ToLower(info.ExpectedSHA256))
	if expectedHex == "" && info.ChecksumURL != "" && info.AssetName != "" {
		var csErr error
		expectedHex, csErr = fetchExpectedSHA256(ctx, info.ChecksumURL, info.AssetName)
		if csErr != nil {
			os.Remove(tmpPath)
			return "", fmt.Errorf("checksum lookup failed: %w", csErr)
		}
	}
	if expectedHex == "" {
		os.Remove(tmpPath)
		return "", fmt.Errorf("checksum verification required: no SHA-256 checksum available for %s", info.AssetName)
	}
	actualHex := hex.EncodeToString(hasher.Sum(nil))
	if actualHex != expectedHex {
		os.Remove(tmpPath)
		return "", fmt.Errorf("checksum mismatch for %s: expected %s, got %s", info.AssetName, expectedHex, actualHex)
	}

	return tmpPath, nil
}

// ApplyUpdate replaces the current executable with the downloaded update.
// On Windows, it renames the current exe and places the new one, requiring restart.
// On Unix, it replaces in place.
func ApplyUpdate(downloadedPath string) error {
	currentExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get current executable path: %w", err)
	}
	currentExe, err = filepath.EvalSymlinks(currentExe)
	if err != nil {
		return fmt.Errorf("failed to resolve executable path: %w", err)
	}

	// Handle .tar.gz for Linux or plain binary
	var newBinaryPath string
	if strings.HasSuffix(downloadedPath, ".tar.gz") || strings.HasSuffix(downloadedPath, ".tgz") {
		extracted, err := extractTarGz(downloadedPath)
		if err != nil {
			return fmt.Errorf("failed to extract archive: %w", err)
		}
		newBinaryPath = extracted
	} else {
		newBinaryPath = downloadedPath
	}

	// Make new binary executable on Unix
	if runtime.GOOS != "windows" {
		if err := os.Chmod(newBinaryPath, 0755); err != nil {
			return fmt.Errorf("failed to chmod: %w", err)
		}
	}

	if runtime.GOOS == "windows" {
		// On Windows, rename current exe to .old, then move new one in place
		oldPath := currentExe + ".old"
		_ = os.Remove(oldPath) // Remove any previous .old file

		if err := os.Rename(currentExe, oldPath); err != nil {
			return fmt.Errorf("failed to rename current executable: %w", err)
		}

		if err := copyFile(newBinaryPath, currentExe); err != nil {
			// Try to restore
			_ = os.Rename(oldPath, currentExe)
			return fmt.Errorf("failed to install new executable: %w", err)
		}

		// Clean up
		_ = os.Remove(newBinaryPath)
		// Note: .old file will be removed on next update or manually
	} else {
		// On Unix, stage in the target directory and atomically rename to avoid ETXTBSY.
		tmpTarget, err := os.CreateTemp(filepath.Dir(currentExe), ".codeway-mcp-update-*")
		if err != nil {
			return fmt.Errorf("failed to stage update binary: %w", err)
		}
		tmpTargetPath := tmpTarget.Name()
		_ = tmpTarget.Close()
		if err := copyFile(newBinaryPath, tmpTargetPath); err != nil {
			_ = os.Remove(tmpTargetPath)
			return fmt.Errorf("failed to copy staged executable: %w", err)
		}
		if err := os.Chmod(tmpTargetPath, 0o755); err != nil {
			_ = os.Remove(tmpTargetPath)
			return fmt.Errorf("failed to chmod staged executable: %w", err)
		}
		if err := os.Rename(tmpTargetPath, currentExe); err != nil {
			_ = os.Remove(tmpTargetPath)
			return fmt.Errorf("failed to replace executable: %w", err)
		}
		_ = os.Remove(newBinaryPath)
	}

	return nil
}

func fetchLatestRelease(ctx context.Context) (*ReleaseInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPIURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "codeway-mcp/"+Version)
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to check for updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("no releases found")
	}
	if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		if resetStr := resp.Header.Get("X-RateLimit-Reset"); resetStr != "" {
			if ts, parseErr := strconv.ParseInt(resetStr, 10, 64); parseErr == nil && ts > 0 {
				return nil, fmt.Errorf("GitHub API rate limit exceeded (HTTP %d); resets at %s", resp.StatusCode, time.Unix(ts, 0).Local().Format("15:04:05"))
			}
		}
		return nil, fmt.Errorf("GitHub API rate limit exceeded (HTTP %d); try again later or set GITHUB_TOKEN", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("GitHub API access forbidden (HTTP 403); this is usually a temporary rate limit — try again later or set GITHUB_TOKEN")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API error: HTTP %d", resp.StatusCode)
	}

	var release ReleaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("failed to parse release info: %w", err)
	}

	return &release, nil
}

// isDesktopBuild reports whether the running binary is the GUI build (codeway-mcp-desktop).
func isDesktopBuild() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(filepath.Base(exe)), "desktop")
}

func getAssetName() string {
	switch runtime.GOOS {
	case "windows":
		if isDesktopBuild() {
			return "codeway-mcp-desktop-windows-amd64.exe"
		}
		return "codeway-mcp-windows-amd64.exe"
	case "linux":
		if runtime.GOARCH == "arm64" {
			return "codeway-mcp-linux-arm64"
		}
		return "codeway-mcp-linux-amd64"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "codeway-mcp-darwin-arm64"
		}
		return "codeway-mcp-darwin-amd64"
	default:
		return fmt.Sprintf("codeway-mcp-%s-%s", runtime.GOOS, runtime.GOARCH)
	}
}

func normalizeVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

// compareVersions returns -1 if a < b, 0 if a == b, 1 if a > b
func compareVersions(a, b string) int {
	aParts := strings.Split(a, ".")
	bParts := strings.Split(b, ".")

	maxLen := len(aParts)
	if len(bParts) > maxLen {
		maxLen = len(bParts)
	}

	for i := 0; i < maxLen; i++ {
		var aNum, bNum int
		if i < len(aParts) {
			fmt.Sscanf(aParts[i], "%d", &aNum)
		}
		if i < len(bParts) {
			fmt.Sscanf(bParts[i], "%d", &bNum)
		}
		if aNum < bNum {
			return -1
		}
		if aNum > bNum {
			return 1
		}
	}
	return 0
}

func extractTarGz(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	gzr, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	tmpDir := os.TempDir()

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}

		if header.Typeflag == tar.TypeReg && strings.Contains(header.Name, "codeway-mcp") {
			outPath := filepath.Join(tmpDir, filepath.Base(header.Name))
			outFile, err := os.Create(outPath)
			if err != nil {
				return "", err
			}
			n, err := io.Copy(outFile, io.LimitReader(tr, maxUpdateBytes+1))
			if err != nil {
				outFile.Close()
				os.Remove(outPath)
				return "", err
			}
			if n > maxUpdateBytes {
				outFile.Close()
				os.Remove(outPath)
				return "", fmt.Errorf("extracted archive entry exceeds maximum size (%d bytes)", maxUpdateBytes)
			}
			outFile.Close()
			return outPath, nil
		}
	}

	return "", fmt.Errorf("binary not found in archive")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	return out.Close()
}

func fetchExpectedSHA256(ctx context.Context, checksumURL, assetName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "codeway-mcp/"+Version)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d fetching checksums", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && filepath.Base(strings.TrimPrefix(fields[1], "*")) == assetName {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksum entry for %q not found", assetName)
}
