package internal_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
)

type goPackage struct {
	ImportPath string   `json:"ImportPath"`
	Imports    []string `json:"Imports"`
}

func TestDependencyBoundaries(t *testing.T) {
	cmd := exec.Command("go", "list", "-json", "./...")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -json ./... failed: %v", err)
	}

	const modulePrefix = "github.com/oasis-ops/oasis/"
	dec := json.NewDecoder(bytes.NewReader(out))

	forbiddenStoreImports := []string{
		modulePrefix + "internal/auth",
		modulePrefix + "internal/api",
		modulePrefix + "internal/fleet",
		modulePrefix + "internal/jobs",
		modulePrefix + "internal/flights",
		modulePrefix + "internal/bmc",
		modulePrefix + "internal/notify",
		modulePrefix + "internal/stream",
		modulePrefix + "internal/agenthub",
	}

	for {
		var pkg goPackage
		if err := dec.Decode(&pkg); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode go list output: %v", err)
		}

		switch {
		case pkg.ImportPath == modulePrefix+"pkg/protocol" || strings.HasPrefix(pkg.ImportPath, modulePrefix+"pkg/protocol/"):
			for _, imp := range pkg.Imports {
				if strings.HasPrefix(imp, modulePrefix+"internal/") || strings.Contains(imp, ".") {
					t.Errorf("%s must only import stdlib, got %q", pkg.ImportPath, imp)
				}
			}

		case pkg.ImportPath == modulePrefix+"internal/domain" || strings.HasPrefix(pkg.ImportPath, modulePrefix+"internal/domain/"):
			for _, imp := range pkg.Imports {
				if strings.HasPrefix(imp, modulePrefix+"internal/") ||
					imp == "net/http" ||
					strings.HasPrefix(imp, "github.com/jackc/pgx") ||
					strings.HasPrefix(imp, "golang.org/x/crypto/ssh") {
					t.Errorf("internal/domain violation: %s must not import %q", pkg.ImportPath, imp)
				}
			}

		case pkg.ImportPath == modulePrefix+"internal/store" || strings.HasPrefix(pkg.ImportPath, modulePrefix+"internal/store/"):
			for _, imp := range pkg.Imports {
				for _, bad := range forbiddenStoreImports {
					if imp == bad || strings.HasPrefix(imp, bad+"/") {
						t.Errorf("internal/store violation: %s must not import %q", pkg.ImportPath, imp)
					}
				}
			}

		case pkg.ImportPath == modulePrefix+"internal/api" || strings.HasPrefix(pkg.ImportPath, modulePrefix+"internal/api/"):
			for _, imp := range pkg.Imports {
				if strings.HasPrefix(imp, "github.com/jackc/pgx") {
					t.Errorf("internal/api violation: %s must not import %q", pkg.ImportPath, imp)
				}
			}

		case pkg.ImportPath == modulePrefix+"internal/agent" || strings.HasPrefix(pkg.ImportPath, modulePrefix+"internal/agent/"):
			for _, imp := range pkg.Imports {
				if strings.HasPrefix(imp, "github.com/jackc/pgx") ||
					strings.HasPrefix(imp, modulePrefix+"internal/store") ||
					strings.HasPrefix(imp, modulePrefix+"internal/api") {
					t.Errorf("internal/agent violation: %s must not import %q", pkg.ImportPath, imp)
				}
			}
		}
	}
}
