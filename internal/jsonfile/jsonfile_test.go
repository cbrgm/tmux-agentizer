package jsonfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `{
  "zeta": 1,
  "alpha": {
    "b": true,
    "a": [
      1,
      2
    ]
  }
}
`

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEditKeepsOrderAndAddsAtTheEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, sample)
	err := Edit(path, func(o *Object) error { return o.Set("added", "x") })
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSuffix(sample, "\n}\n") + ",\n  \"added\": \"x\"\n}\n"
	if got := read(t, path); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("the file mode changed to %v", info.Mode().Perm())
	}
}

func TestEditWithoutChangeDoesNotWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, sample)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := Edit(path, func(*Object) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); !info.ModTime().Equal(old) {
		t.Fatal("an edit that changes nothing must leave the file alone")
	}
}

func TestEditLeavesABrokenFileAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, "{ not json")
	if err := Edit(path, func(o *Object) error { return o.Set("a", 1) }); err == nil {
		t.Fatal("expected an error")
	}
	if got := read(t, path); got != "{ not json" {
		t.Fatalf("the file was rewritten: %q", got)
	}
}

func TestEditCreatesAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Edit(path, func(o *Object) error { return o.Set("a", 1) }); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "{\n  \"a\": 1\n}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestEditWritesThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "real.json"), filepath.Join(dir, "settings.json")
	write(t, target, sample)
	if err := os.Symlink(target, link); err != nil {
		t.Skip("cannot create symlinks here")
	}
	if err := Edit(link, func(o *Object) error { o.Del("zeta"); return nil }); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a file")
	}
	if got := read(t, target); got == sample {
		t.Fatal("the change did not reach the file behind the symlink")
	}
}

func TestChild(t *testing.T) {
	var o Object
	if err := o.Set("n", 3); err != nil {
		t.Fatal(err)
	}
	if n, err := Child[int](o, "n"); err != nil || n != 3 {
		t.Fatalf("got %d, %v", n, err)
	}
	if n, err := Child[int](o, "absent"); err != nil || n != 0 {
		t.Fatalf("a missing member should be the zero value, got %d, %v", n, err)
	}
	if _, err := Child[string](o, "n"); err == nil {
		t.Fatal("a member of another shape should be an error")
	}
}

func TestEditDoesNotReformatWhatItDoesNotChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := "{\n    \"model\": \"x\",\n    \"list\": [1, 2]\n}\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Edit(path, func(o *Object) error { return o.Set("model", "x") }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Fatalf("an edit without effect rewrote the file:\n%s", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}
