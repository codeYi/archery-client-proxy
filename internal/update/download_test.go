package update

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	assetBase = "https://github.com/" + repo + "/releases/download/v1.2.3/"
	payload   = "test installer"
)

func windowsUpdate() (Result, string) {
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	return Result{
		Tag: "v1.2.3", Ready: true, File: windowsFile, Size: int64(len(payload)),
		repository: repo, digest: "sha256:" + hash,
	}, hash + "  " + windowsFile + "\n"
}

func TestChecksumMatchesExactFilenameAndDigest(t *testing.T) {
	r, line := windowsUpdate()
	for _, invalid := range []string{
		"", line + line, strings.Replace(line, windowsFile, windowsFile+".bak", 1),
		"1234  " + windowsFile, strings.Repeat("z", 64) + "  " + windowsFile,
		strings.Repeat("0", 64) + "  " + windowsFile,
	} {
		if _, err := r.checksum([]byte(invalid)); !errors.Is(err, errHash) {
			t.Errorf("accepted invalid checksum %q", invalid)
		}
	}
}

func TestDownloadVerifiedAndNoOverwrite(t *testing.T) {
	r, line := windowsUpdate()
	sums := reply{assetBase + "SHA256SUMS", 200, strings.Repeat("0", 64) + "  " + macFile + "\r\n" + line}
	mockGitHub(t, sums, reply{assetBase + windowsFile, 200, payload}, sums)
	dir := t.TempDir()
	dest, err := r.Download(t.Context(), dir)
	if err != nil || dest != filepath.Join(dir, "ArcheryDesktop-windows-amd64-v1.2.3.exe") {
		t.Fatalf("download: %q, %v", dest, err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != payload {
		t.Fatalf("unexpected contents: %q, %v", got, err)
	}
	if err := os.WriteFile(dest, []byte("existing file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Download(t.Context(), dir); err == nil {
		t.Fatal("accepted duplicate destination")
	}
	got, err = os.ReadFile(dest)
	if err != nil || string(got) != "existing file" {
		t.Fatalf("replaced existing contents: %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary files remain: %v, %v", entries, err)
	}
}

func TestFailedDownloadLeavesNoFiles(t *testing.T) {
	r, line := windowsUpdate()
	for _, tc := range []struct {
		name, body string
	}{
		{"short", payload[:len(payload)-1]},
		{"oversized", payload + "x"},
		{"modified", "X" + payload[1:]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mockGitHub(t, reply{assetBase + "SHA256SUMS", 200, line}, reply{assetBase + windowsFile, 200, tc.body})
			dir := t.TempDir()
			dest, err := r.Download(t.Context(), dir)
			if !errors.Is(err, errHash) || dest != "" {
				t.Fatalf("unexpected download: %q, %v", dest, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("unexpected files: %v, %v", entries, err)
			}
		})
	}
}

func TestMissingUpdateCannotDownload(t *testing.T) {
	mockGitHub(t)
	if _, err := (Result{Tag: "v1.2.3", File: windowsFile, repository: repo}).Download(t.Context(), t.TempDir()); err == nil {
		t.Fatal("accepted pending release")
	}
}
