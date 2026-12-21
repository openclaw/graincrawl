package deps_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"testing"
)

func TestSQLiteLibcVersion(t *testing.T) {
	t.Setenv("GOWORK", "off")
	const sqlitePath = "modernc.org/sqlite"
	const libcPath = "modernc.org/libc"

	type module struct {
		Path, Version, GoMod string
		Replace              *module
	}
	selected := make(map[string]module)
	modules := json.NewDecoder(bytes.NewReader(goOutput(t, "list", "-mod=readonly", "-m", "-json", sqlitePath+"/...", libcPath+"/...")))
	for {
		var m module
		err := modules.Decode(&m)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		path := m.Path
		if m.Replace != nil {
			m = *m.Replace
		}
		selected[path] = m
	}

	sqlite, ok := selected[sqlitePath]
	if !ok {
		t.Skip("SQLite is absent from the module graph")
	}
	if sqlite.GoMod == "" {
		t.Fatal("go list returned no go.mod for the selected SQLite module")
	}
	var manifest struct {
		Require []struct{ Path, Version string }
	}
	if err := json.Unmarshal(goOutput(t, "mod", "edit", "-json", sqlite.GoMod), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, required := range manifest.Require {
		if required.Path != libcPath {
			continue
		}
		libc, ok := selected[libcPath]
		if !ok {
			t.Fatal("SQLite requires modernc.org/libc but go list returned no selection")
		}
		if libc.Path != libcPath || libc.Version == "" {
			t.Skip("the libc replacement has no comparable upstream module version")
		}
		if libc.Version != required.Version {
			t.Fatalf("SQLite requires %s@%s, selected %s@%s", libcPath, required.Version, libcPath, libc.Version)
		}
		return
	}
	t.Skip("the selected SQLite module has no direct modernc.org/libc requirement")
}

func goOutput(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go %s: %v", args[0], err)
	}
	return out
}
