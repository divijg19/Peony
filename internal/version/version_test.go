package version

import "testing"

func TestCurrentUsesInjectedVersion(t *testing.T) {
	previous := Version
	t.Cleanup(func() {
		Version = previous
	})

	Version = "v9.9.9"
	if got := Current(); got != "v9.9.9" {
		t.Fatalf("Current() = %q, want v9.9.9", got)
	}
}

func TestCurrentAlwaysReturnsSomething(t *testing.T) {
	previous := Version
	t.Cleanup(func() {
		Version = previous
	})

	Version = ""
	if got := Current(); got == "" {
		t.Fatal("Current() returned an empty version")
	}
}
