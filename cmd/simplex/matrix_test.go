package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hedronite/simplex/internal/exitcode"
	"github.com/Hedronite/simplex/internal/failure"
	"github.com/Hedronite/simplex/matrix"
)

// Every boundary case under testdata/matrix reduces through the CLI to its
// committed simplex.matrix/v0 golden, byte for byte.
func TestMatrixGoldens(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "matrix")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read matrix goldens: %v", err)
	}
	cases := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		cases++
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			rows := filepath.Join(root, name, "rows")
			want, err := os.ReadFile(filepath.Join(root, name, "expected.json"))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			r := invoke(t, upDeps(), "matrix", "--rows", rows)
			if r.code != exitcode.Green {
				t.Fatalf("exit %d, want 0 (stderr %q)", r.code, r.stderr)
			}
			if r.stdout != string(want) {
				t.Fatalf("mesh document:\n got  %s\n want %s", r.stdout, want)
			}
			if r.stderr != "" {
				t.Fatalf("matrix must be quiet on stderr, got %q", r.stderr)
			}
		})
	}
	if cases == 0 {
		t.Fatal("testdata/matrix holds no golden cases")
	}
}

func TestMatrixAcceptsSingleRowAndSkipsOtherEntries(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "one.json"),
		`{"vantage": "Alpha", "host": "Spoke", "result": "UP"}`)
	writeFile(t, filepath.Join(dir, "notes.txt"), "ignored")
	if err := os.Mkdir(filepath.Join(dir, "nested.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := invoke(t, upDeps(), "matrix", "--rows", dir)
	if r.code != exitcode.Green {
		t.Fatalf("exit %d, want 0 (stderr %q)", r.code, r.stderr)
	}
	var mesh matrix.Mesh
	if err := json.Unmarshal([]byte(r.stdout), &mesh); err != nil {
		t.Fatalf("stdout is not a mesh document: %v", err)
	}
	if mesh.APIVersion != matrix.APIVersion || mesh.Quorum != 1 {
		t.Fatalf("mesh header = %+v", mesh)
	}
	if len(mesh.Vantages) != 1 || mesh.Vantages[0] != "alpha" {
		t.Fatalf("vantages = %v", mesh.Vantages)
	}
	if len(mesh.Hosts) != 1 || mesh.Hosts[0].Host != "spoke" || mesh.Hosts[0].Status != matrix.ResultUp {
		t.Fatalf("hosts = %+v", mesh.Hosts)
	}
}

func TestMatrixUsageErrors(t *testing.T) {
	t.Run("missing rows flag", func(t *testing.T) {
		r := invoke(t, upDeps(), "matrix")
		if r.code != exitcode.Config {
			t.Fatalf("exit %d, want 3", r.code)
		}
		if !strings.Contains(r.stderr, "--rows") {
			t.Fatalf("stderr does not name the flag: %q", r.stderr)
		}
	})
	t.Run("unexpected argument", func(t *testing.T) {
		r := invoke(t, upDeps(), "matrix", "extra", "--rows", t.TempDir())
		if r.code != exitcode.Config {
			t.Fatalf("exit %d, want 3", r.code)
		}
	})
	t.Run("no json files", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "notes.txt"), "ignored")
		r := invoke(t, upDeps(), "matrix", "--rows", dir)
		if r.code != exitcode.Config {
			t.Fatalf("exit %d, want 3 (stderr %q)", r.code, r.stderr)
		}
		if !strings.Contains(r.stderr, "no *.json") {
			t.Fatalf("stderr = %q", r.stderr)
		}
	})
}

func TestMatrixMalformedFiles(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
	}{
		{"empty", "empty.json", "  \n"},
		{"bad json", "bad.json", "{"},
		{"bad array", "array.json", "["},
		{"bad row", "row.json", `{"vantage": 1}`},
		{"unsupported version", "version.json", `{"apiVersion": "simplex.matrix/v9"}`},
		{"probe bad json", "probe-bad.json", `{"apiVersion": "simplex.probe/v0", "vantage": []}`},
		{"probe no vantage", "probe-nov.json",
			`{"apiVersion": "simplex.probe/v0", "checks": [{"host": "spoke", "result": "up"}]}`},
		{"probe no checks", "probe-noc.json",
			`{"apiVersion": "simplex.probe/v0", "vantage": {"id": "alpha"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, tc.file), tc.content)
			r := invoke(t, upDeps(), "matrix", "--rows", dir)
			if r.code != exitcode.Config {
				t.Fatalf("exit %d, want 3 (stderr %q)", r.code, r.stderr)
			}
			if !strings.Contains(r.stderr, tc.file) {
				t.Fatalf("stderr does not name the file: %q", r.stderr)
			}
		})
	}
}

func TestMatrixReadErrors(t *testing.T) {
	t.Run("missing directory", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "absent")
		r := invoke(t, upDeps(), "matrix", "--rows", missing)
		if r.code != exitcode.Runtime {
			t.Fatalf("exit %d, want 4 (stderr %q)", r.code, r.stderr)
		}
	})
	t.Run("unreadable row file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "rows.json")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		r := invoke(t, upDeps(), "matrix", "--rows", dir)
		if r.code != exitcode.Runtime {
			t.Fatalf("exit %d, want 4 (stderr %q)", r.code, r.stderr)
		}
	})
}

func TestMatrixStdoutWriteError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "row.json"), `{"vantage": "alpha", "host": "spoke", "result": "up"}`)
	err := runMatrix(&matrixFlags{rows: dir}, errWriter{})
	if err == nil {
		t.Fatal("a failing stdout writer must return an error")
	}
	if code := failure.CodeOf(err); code != exitcode.Runtime {
		t.Fatalf("failure code = %d, want 4 (%v)", code, err)
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
