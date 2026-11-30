package jinn

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the documented installer and the published install.sh with local
// release fixtures. In particular, verification failures must exit before
// extraction or installation.
func TestDocumentedInstaller(t *testing.T) {
	usage, err := os.ReadFile("../../references/usage.md")
	must(t, err)
	sections := strings.SplitN(string(usage), "```sh\nif ! command -v jinn", 2)
	if len(sections) != 2 {
		t.Fatal("missing install example")
	}
	testInstaller(t, []string{"-c", "if ! command -v jinn" + strings.SplitN(sections[1], "```", 2)[0]})
}
func TestInstallScript(t *testing.T) {
	path, err := filepath.Abs("../../install.sh")
	must(t, err)
	script, err := os.ReadFile(path)
	must(t, err)
	// curl -fsSL .../install.sh | sh: the script reads from stdin.
	testInstaller(t, []string{"-s"}, script...)
	usage, err := os.ReadFile("../../references/usage.md")
	must(t, err)
	contains(t, string(usage), "curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh")
}
func testInstaller(t *testing.T, shellArgs []string, stdin ...byte) {
	payload := []byte("#!/bin/sh\nexit 0\n")
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	writer := tar.NewWriter(zipped)
	must(t, writer.WriteHeader(&tar.Header{Name: "jinn", Mode: 0755, Size: int64(len(payload))}))
	_, err := writer.Write(payload)
	must(t, err)
	must(t, writer.Close())
	must(t, zipped.Close())
	checksum := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	for _, tt := range []struct {
		name, os, arch, asset, checksum string
		success                         bool
	}{
		{"linux amd64", "Linux", "x86_64", "jinn_linux_amd64.tar.gz", "valid", true},
		{"linux arm64", "Linux", "aarch64", "jinn_linux_arm64.tar.gz", "valid", true},
		{"darwin amd64", "Darwin", "x86_64", "jinn_darwin_amd64.tar.gz", "valid", true},
		{"darwin arm64", "Darwin", "arm64", "jinn_darwin_arm64.tar.gz", "valid", true},
		{"bad checksum", "Linux", "x86_64", "jinn_linux_amd64.tar.gz", "bad", false},
		{"missing checksum", "Linux", "x86_64", "jinn_linux_amd64.tar.gz", "missing", false},
		{"duplicate checksum", "Linux", "x86_64", "jinn_linux_amd64.tar.gz", "duplicate", false},
		{"missing archive", "Linux", "x86_64", "jinn_linux_amd64.tar.gz", "no archive", false},
		{"unsupported OS", "Other", "x86_64", "", "valid", false},
		{"unsupported arch", "Linux", "other", "", "valid", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			directory := t.TempDir()
			home := filepath.Join(directory, "home")
			release := filepath.Join(directory, "release")
			bin := filepath.Join(directory, "tools")
			for _, path := range []string{home, release, bin} {
				must(t, os.Mkdir(path, 0700))
			}
			// Only these system programs are on PATH; an existing jinn cannot skip installation.
			for _, tool := range []string{"mktemp", "rm", "cp", "awk", "sha256sum", "shasum", "tar", "gzip", "install"} {
				path, err := exec.LookPath(tool)
				if err != nil {
					continue
				}
				must(t, os.Symlink(path, filepath.Join(bin, tool)))
			}
			must(t, os.WriteFile(filepath.Join(bin, "uname"), []byte("#!/bin/sh\ncase \"$1\" in -s) echo \"$JINN_TEST_OS\";; -m) echo \"$JINN_TEST_ARCH\";; *) exit 1;; esac\n"), 0755))
			must(t, os.WriteFile(filepath.Join(bin, "curl"), []byte(`#!/bin/sh
output=
asset=
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output) output=$2; shift 2 ;;
    --proto|--proto-redir) shift 2 ;;
    --fail|--location|--silent|--show-error) shift ;;
    https://github.com/jinnhaven/skills/releases/latest/download/*) asset=${1##*/}; shift ;;
    *) exit 1 ;;
  esac
done
cp "$JINN_TEST_RELEASE/$asset" "$output"
`), 0755))
			if tt.asset != "" && tt.checksum != "no archive" {
				must(t, os.WriteFile(filepath.Join(release, tt.asset), archive.Bytes(), 0600))
			}
			expected := checksum + "  " + tt.asset + "\n"
			checksums := expected + strings.Repeat("0", 64) + "  other_asset.tar.gz\n"
			switch tt.checksum {
			case "bad":
				checksums = strings.Repeat("0", 64) + "  " + tt.asset + "\n"
			case "missing":
				checksums = strings.Repeat("0", 64) + "  other_asset.tar.gz\n"
			case "duplicate":
				checksums = expected + expected
			}
			must(t, os.WriteFile(filepath.Join(release, "checksums.txt"), []byte(checksums), 0600))
			child := exec.Command("/bin/sh", shellArgs...)
			child.Stdin = bytes.NewReader(stdin)
			child.Env = []string{"HOME=" + home, "PATH=" + bin, "JINN_TEST_RELEASE=" + release, "JINN_TEST_OS=" + tt.os, "JINN_TEST_ARCH=" + tt.arch}
			output, err := child.CombinedOutput()
			installed := filepath.Join(home, ".jinn", "bin", "jinn")
			if !tt.success {
				if err == nil {
					t.Fatalf("installer accepted failure fixture: %s", output)
				}
				if _, err := os.Stat(installed); !os.IsNotExist(err) {
					t.Fatal("installed unverified binary")
				}
				return
			}
			if err != nil {
				t.Fatalf("installer: %v\n%s", err, output)
			}
			data, err := os.ReadFile(installed)
			must(t, err)
			equal(t, data, payload)
			info, err := os.Stat(installed)
			must(t, err)
			equal(t, info.Mode().Perm(), os.FileMode(0755))
		})
	}
}
