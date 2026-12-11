package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallScriptHelpWorksFromFileAndStdin(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}

	script := filepath.Join("..", "..", "install.sh")
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatalf("read install script: %v", err)
	}
	piped := exec.Command("bash", "-s", "--", "--help")
	piped.Stdin = bytes.NewReader(data)
	for _, cmd := range []*exec.Cmd{exec.Command("bash", script, "--help"), piped} {
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
		for _, want := range []string{"peony", "bloom", "checksums.txt", "--version", "--bin-dir", "--no-bloom"} {
			if !strings.Contains(string(output), want) {
				t.Fatalf("%v: help missing %q:\n%s", cmd.Args, want, output)
			}
		}
	}
}

func TestInstallScriptVerifyChecksum(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}

	script := filepath.Join("..", "..", "install.sh")
	tmpDir := t.TempDir()
	assetName := "peony_v1.2.3_linux_amd64.tar.gz"
	archivePath := filepath.Join(tmpDir, assetName)
	archiveBytes := []byte("peony archive bytes")
	if err := os.WriteFile(archivePath, archiveBytes, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	checksumPath := filepath.Join(tmpDir, "checksums.txt")
	sum := fmt.Sprintf("%x", sha256.Sum256(archiveBytes))
	if err := os.WriteFile(checksumPath, []byte(sum+"  "+assetName+"\n"), 0o644); err != nil {
		t.Fatalf("write checksums: %v", err)
	}

	cmd := exec.Command("bash", "-c", `source "$1"; verify_checksum "$2" "$3" "$4"`, "bash", script, archivePath, assetName, checksumPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verify checksum failed: %v\n%s", err, output)
	}
}

func TestInstallerPreservesExistingBinaryOnFailedUpgrade(t *testing.T) {
	for _, command := range []string{"bash", "curl", "tar"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Skipf("%s not available", command)
		}
	}
	if (runtime.GOOS != "linux" && runtime.GOOS != "darwin") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("installer does not support this platform")
	}
	root := t.TempDir()
	binDir := filepath.Join(root, "with spaces", "bin")
	tmpDir := filepath.Join(root, "tmp")
	if err := os.Mkdir(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(root, "payload")
	if err := os.Mkdir(payload, 0o700); err != nil {
		t.Fatal(err)
	}
	baseURL := url.URL{Scheme: "file", Path: root}
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest":
			http.Error(w, "API rate limit exceeded", http.StatusForbidden)
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v1.2.3", http.StatusFound)
		case "/releases/tag/v1.2.3":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer releases.Close()
	script, err := os.ReadFile(filepath.Join("..", "..", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, release := range []struct {
		tag           string
		createArchive bool
		checksum      string
		runnable      bool
		wantError     string
	}{
		{"v1.2.3", true, "valid", true, ""},
		{"v1.2.4", true, "wrong", true, "checksum mismatch"},
		{"v1.2.5", false, "", false, "curl:"},
		{"v1.2.6", true, "valid", false, "could not run the verified Peony binary"},
		{"v1.2.7", true, "", true, "curl:"},
	} {
		t.Run(release.tag, func(t *testing.T) {
			releaseDir := filepath.Join(root, release.tag)
			if err := os.Mkdir(releaseDir, 0o700); err != nil {
				t.Fatal(err)
			}
			asset := fmt.Sprintf("peony_%s_%s_%s.tar.gz", release.tag, runtime.GOOS, runtime.GOARCH)
			if release.createArchive {
				program := "#!/bin/sh\nexit 1\n"
				if release.runnable {
					program = "#!/bin/sh\nprintf '%s\\n' 'peony " + release.tag + "'\n"
				}
				if err := os.WriteFile(filepath.Join(payload, "peony"), []byte(program), 0o755); err != nil {
					t.Fatal(err)
				}
				archive := filepath.Join(releaseDir, asset)
				if output, err := exec.Command("tar", "-czf", archive, "-C", payload, "peony").CombinedOutput(); err != nil {
					t.Fatalf("pack fixture: %v\n%s", err, output)
				}
				if release.checksum != "" {
					data, err := os.ReadFile(archive)
					if err != nil {
						t.Fatal(err)
					}
					if release.checksum == "wrong" {
						data = []byte("bad checksum fixture")
					}
					if err := os.WriteFile(filepath.Join(releaseDir, "checksums.txt"), fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(data), asset), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			args := []string{"-s", "--"}
			if release.wantError != "" {
				args = append(args, "--version", release.tag, "--bin-dir", binDir)
			}
			cmd := exec.Command("bash", args...)
			cmd.Stdin = bytes.NewReader(script)
			cmd.Env = append(os.Environ(),
				"TMPDIR="+tmpDir,
				"PEONY_INSTALL_DIR="+binDir,
				"XDG_BIN_HOME="+filepath.Join(root, "xdg-bin"),
				"PEONY_INSTALL_BASE_URL="+baseURL.String(),
				"PEONY_INSTALL_LATEST_API_URL="+releases.URL+"/api/latest",
				"PEONY_INSTALL_LATEST_PAGE_URL="+releases.URL+"/releases/latest",
				"PEONY_INSTALL_LATEST_TAG=",
				"HOME="+releaseDir,
				"ZDOTDIR="+releaseDir,
				"XDG_CONFIG_HOME="+releaseDir,
			)
			output, err := cmd.CombinedOutput()
			if (err == nil) != (release.wantError == "") || !strings.Contains(string(output), release.wantError) {
				t.Fatalf("install error = %v, output:\n%s", err, output)
			}
			for _, path := range []string{".bashrc", ".zshrc", "fish"} {
				if _, err := os.Lstat(filepath.Join(releaseDir, path)); !os.IsNotExist(err) {
					t.Fatalf("install touched shell configuration %s: %v", path, err)
				}
			}
			target, err := os.Readlink(filepath.Join(binDir, "bloom"))
			if err != nil || target != "peony" {
				t.Fatalf("Bloom launcher = %q, err = %v; want link to peony", target, err)
			}
			installed, err := exec.Command(filepath.Join(binDir, "peony")).CombinedOutput()
			if err != nil || string(installed) != "peony v1.2.3\n" {
				t.Fatalf("installed binary returned %q, err = %v", installed, err)
			}
			for _, dir := range []string{tmpDir, binDir} {
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if dir != binDir || (entry.Name() != "peony" && entry.Name() != "bloom") {
						t.Fatalf("unexpected installer output in %s: %s", dir, entry.Name())
					}
				}
			}
		})
	}
	t.Run("binary only", func(t *testing.T) {
		destination := filepath.Join(root, "binary-only")
		cmd := exec.Command("bash", "-s", "--", "--version", "v1.2.3", "--bin-dir", destination, "--no-bloom")
		cmd.Stdin = bytes.NewReader(script)
		cmd.Env = append(os.Environ(), "PEONY_INSTALL_BASE_URL="+baseURL.String())
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("binary-only install: %v\n%s", err, output)
		}
		if _, err := os.Stat(filepath.Join(destination, "peony")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(destination, "bloom")); !os.IsNotExist(err) {
			t.Fatalf("binary-only install created a launcher: %v", err)
		}
	})
}

func TestInstallScriptBloomLauncherPreservesExistingEntries(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	script := filepath.Join("..", "..", "install.sh")
	dir := t.TempDir()
	link := filepath.Join(dir, "bloom")
	run := func() {
		t.Helper()
		cmd := exec.Command("bash", "-c", `source "$1"; BIN_DIR="$2"; install_bloom_launcher`, "bash", script, dir)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install Bloom: %v\n%s", err, output)
		}
	}
	run()
	run()
	if target, err := os.Readlink(link); err != nil || target != "peony" {
		t.Fatalf("Bloom link = %q, err = %v", target, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link, []byte("a different application"), 0o755); err != nil {
		t.Fatal(err)
	}
	run()
	if data, err := os.ReadFile(link); err != nil || string(data) != "a different application" {
		t.Fatalf("unrelated Bloom entry changed: %q, %v", data, err)
	}
}
