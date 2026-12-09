package pi

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallWritesTheExtensionOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	if _, absent, err := missing(); err != nil || len(absent) != 1 {
		t.Fatalf("nothing installed yet, got %v, %v", absent, err)
	}
	path, err := install("/opt/my tools/tmux-agentizer")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if path != filepath.Join(dir, "extensions", "tmux-agentizer.ts") || !strings.Contains(string(got), `const bin = "/opt/my tools/tmux-agentizer";`) {
		t.Fatalf("want the extension with the binary's path in %s, got:\n%s", path, got)
	}
	if _, absent, err := missing(); err != nil || len(absent) != 0 {
		t.Fatalf("installed, but missing says %v, %v", absent, err)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(string(got), `"idle"`, `"old"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, absent, _ := missing(); len(absent) != 1 {
		t.Fatal("an extension from another version should be reported")
	}
}

func TestUninstallLeavesAForeignFileAlone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	path := filepath.Join(dir, "extensions", "tmux-agentizer.ts")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("// my own\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := uninstall(); err == nil {
		t.Fatal("want an error for a file install did not write")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the foreign file is gone")
	}
}

// Runs the extension itself under node, with a stand-in for pi that fires
// one session's events, and checks what it would report.
func TestExtensionReports(t *testing.T) {
	if exec.Command("node", "--experimental-strip-types", "-e", "").Run() != nil {
		t.Skip("needs a node that can run TypeScript")
	}
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("TMUX_PANE", "%1")
	log := filepath.Join(dir, "calls.log")
	stub := filepath.Join(dir, "stub")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho \"$*\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := install(stub)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("node", "--experimental-strip-types", "--no-warnings", "testdata/drive.mjs", path).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	const who = "report --agent pi --session s1 --path /repo"
	want := strings.Join([]string{
		who + " idle",
		who + " --subject fix the build working",
		who + " working",
		who + " --reason Run rm -rf build? blocked",
		who + " working",
		who + " --result All tests pass. done",
		who + " working",
		who + " --reason rate limited error",
		who + " working",
		who + " idle",
		who + " clear",
	}, "\n") + "\n"
	if got, _ := os.ReadFile(log); string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
