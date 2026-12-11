package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoStandaloneBloomCommandPackage(t *testing.T) {
	path := filepath.Join("..", "..", "cmd", "bloom")
	_, err := os.Stat(path)
	if err == nil {
		t.Fatal("cmd/bloom should not exist for single-binary distribution")
	}
	if !os.IsNotExist(err) {
		t.Fatalf("stat cmd/bloom: %v", err)
	}
}

func TestReleaseWorkflowBuildsSinglePeonyBinaryAssets(t *testing.T) {
	path := filepath.Join("..", "..", ".github", "workflows", "release.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read release workflow: %v", err)
	}
	source := string(data)
	for _, want := range []string{
		"RELEASE_TAG:",
		"inputs.tag",
		"jobs:",
		"test:",
		"build:",
		"release:",
		"strategy:",
		"matrix:",
		"actions/upload-artifact@v7",
		"actions/download-artifact@v8",
		"ref: refs/tags/${{ env.RELEASE_TAG }}",
		"ref: ${{ needs.test.outputs.commit }}",
		"uses: ./.github/actions/validate",
		"needs: [test, build]",
		"group: release-publish",
		"queue: max",
		"peony_${RELEASE_TAG}_${GOOS}_${GOARCH}",
		"go-version: '1.27.x'",
		"check-latest: true",
		"go build \\",
		"-trimpath",
		"-X github.com/divijg19/peony/internal/version.Version=",
		"./cmd/peony",
		"tar --sort=name",
		"LICENSE README.txt peony",
		"sha256sum \"${expected[@]}\" > checksums.txt",
		"checksums.txt",
		"manifest.txt",
		"fail_on_unmatched_files: true",
		"overwrite_files: true",
		"softprops/action-gh-release@v3",
		"target_commitish: ${{ needs.test.outputs.commit }}",
		"make_latest: ${{ needs.test.outputs.prerelease == 'true' && 'false' || 'legacy' }}",
		"prerelease: ${{ needs.test.outputs.prerelease == 'true' }}",
		"release/peony_${{ env.RELEASE_TAG }}_linux_amd64.tar.gz",
		"release/peony_${{ env.RELEASE_TAG }}_linux_arm64.tar.gz",
		"release/peony_${{ env.RELEASE_TAG }}_darwin_amd64.tar.gz",
		"release/peony_${{ env.RELEASE_TAG }}_darwin_arm64.tar.gz",
		"release/checksums.txt",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("release workflow missing %q", want)
		}
	}
	if strings.Contains(source, "cmd/bloom") || strings.Contains(source, "/bloom") {
		t.Fatal("release workflow should not build or package a standalone bloom binary")
	}
	if strings.Contains(source, "<<EOF") || strings.Contains(source, "<<'EOF'") {
		t.Fatal("release workflow should not use YAML-fragile heredocs")
	}
}

func TestReleaseWorkflowValidatesAndClassifiesTags(t *testing.T) {
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	_, step, found := strings.Cut(string(data), "        id: tag\n        run: |\n")
	if !found {
		t.Fatal("release workflow has no tag validation step")
	}
	body, _, _ := strings.Cut(step, "\n      - name:")
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	git("init", "--quiet", "--template=")
	git("-c", "user.name=Peony", "-c", "user.email=peony@example.invalid", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "-m", "Release fixture")
	commit := git("rev-parse", "HEAD")
	parent := commit
	git("-c", "user.name=Peony", "-c", "user.email=peony@example.invalid", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "-m", "Moved tag fixture")
	commit = git("rev-parse", "HEAD")

	for _, test := range []struct {
		tag, pushed, want, wantError string
	}{
		{"v0.9.0", commit, "false", ""},
		{"v0.9.0-rc.1", commit, "true", ""},
		{"v0.9.0-rc.1+build-2", "", "true", ""},
		{"v0.9.0+build-2", "", "false", ""},
		{"v0.9.0+001", "", "false", ""},
		{"v0.9.0-01", "", "", "Invalid release tag:"},
		{"v00.9.0", "", "", "Invalid release tag:"},
		{"v0.9.0-rc+", "", "", "Invalid release tag:"},
		{"v0.9.1", parent, "", "moved after the triggering push"},
	} {
		t.Run(test.tag, func(t *testing.T) {
			git("tag", "--no-sign", test.tag)
			outputFile := filepath.Join(t.TempDir(), "outputs")
			cmd := exec.Command("bash", "-c", body)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "RELEASE_TAG="+test.tag, "TAG_PUSH_SHA="+test.pushed, "GITHUB_OUTPUT="+outputFile)
			output, err := cmd.CombinedOutput()
			if test.wantError != "" {
				if err == nil || !strings.Contains(string(output), test.wantError) {
					t.Fatalf("expected tag validation failure: %v\n%s", err, output)
				}
				if _, err := os.Stat(outputFile); !os.IsNotExist(err) {
					t.Fatalf("invalid tag should not produce release outputs: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("tag validation failed: %v\n%s", err, output)
			}
			metadata, err := os.ReadFile(outputFile)
			want := "commit=" + commit + "\nprerelease=" + test.want + "\n"
			if err != nil || string(metadata) != want {
				t.Fatalf("release outputs = %q, err = %v; want %q", metadata, err, want)
			}
		})
	}

	t.Run("publishing rechecks the remote tag", func(t *testing.T) {
		_, step, found := strings.Cut(string(data), "      - name: Verify release tag before publishing\n")
		if !found {
			t.Fatal("release workflow has no publish-time tag check")
		}
		_, step, found = strings.Cut(step, "        run: |\n")
		if !found {
			t.Fatal("publish-time tag check has no run block")
		}
		body, _, _ := strings.Cut(step, "\n      - name:")
		git("remote", "add", "origin", repo)
		git("-c", "user.name=Peony", "-c", "user.email=peony@example.invalid", "tag", "--no-sign", "-m", "Annotated tag", "v0.9.2")
		for _, test := range []struct {
			tag, validated, wantError string
		}{
			{"v0.9.0", commit, ""},
			{"v0.9.2", commit, ""},
			{"v0.9.2", parent, "moved after validation"},
		} {
			cmd := exec.Command("bash", "-c", body)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "RELEASE_TAG="+test.tag, "VALIDATED_COMMIT="+test.validated)
			output, err := cmd.CombinedOutput()
			if (err != nil) != (test.wantError != "") || !strings.Contains(string(output), test.wantError) {
				t.Fatalf("publish-time tag check for %s at %s: %v\n%s", test.tag, test.validated, err, output)
			}
		}
	})
}

func TestCIWorkflowChecksFormattingTestsVetAndBuild(t *testing.T) {
	path := filepath.Join("..", "..", ".github", "workflows", "ci.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read ci workflow: %v", err)
	}
	for _, want := range []string{
		"push:\n    branches:\n      - main\n  pull_request:\n  workflow_dispatch:",
		"format('pr-{0}', github.event.pull_request.number)",
		"cancel-in-progress: true",
		"uses: ./.github/actions/validate",
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("CI workflow missing %q", want)
		}
	}
	action, err := os.ReadFile(filepath.Join("..", "..", ".github", "actions", "validate", "action.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"actions/setup-go@v7",
		"go-version: '1.27.x'",
		"check-latest: true",
		"gofmt -l .",
		"go mod tidy -diff",
		"go vet ./...",
		"go test -race ./...",
		`go build -trimpath -o "${output}/peony" ./cmd/peony`,
		"bash -s -- --help < install.sh",
	} {
		if !strings.Contains(string(action), want) {
			t.Fatalf("shared validation action missing %q", want)
		}
	}
}
