package rpc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitectureLockEnforcesZeroExternalDepsAndCleanLayering locks:
//  1. Zero external Go module dependencies (go.mod must have zero `require` lines).
//  2. Strict package layering (`internal/rpc` never imports `cmd/grain`).
func TestArchitectureLockEnforcesZeroExternalDepsAndCleanLayering(t *testing.T) {
	goModPath := filepath.Join("..", "..", "go.mod")
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for lineno, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "require") {
			t.Fatalf("ARCHITECTURE LOCK VIOLATION: go.mod:%d contains external dependency %q (zero external Go deps required)", lineno+1, trimmed)
		}
	}

	clientPath := filepath.Join("client.go")
	clientRaw, err := os.ReadFile(clientPath)
	if err != nil {
		t.Fatalf("read client.go: %v", err)
	}
	if strings.Contains(string(clientRaw), "/cmd/grain") {
		t.Fatalf("ARCHITECTURE LOCK VIOLATION: internal/rpc must never import cmd/grain")
	}
}
