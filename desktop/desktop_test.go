package desktop_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cxykevin/alkaid0-command-runner/desktop"
)

func TestNewDefaults(t *testing.T) {
	d, err := desktop.New(desktop.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	if d.Workspace() != "" {
		t.Fatalf("Workspace = %q, want 空（跟随命令目录）", d.Workspace())
	}
	if len(d.Env()) == 0 {
		t.Fatal("Env 为空，期望继承进程环境")
	}

	shell, args := d.Shell()
	wantShell := "sh"
	if runtime.GOOS == "windows" {
		wantShell = "cmd"
	}
	if shell != wantShell {
		t.Fatalf("Shell = %q, want %q", shell, wantShell)
	}
	if len(args) == 0 {
		t.Fatal("Shell 参数为空")
	}
}

func TestWorkspaceAbs(t *testing.T) {
	dir := t.TempDir()
	d, err := desktop.New(desktop.Options{Workspace: dir})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	want, _ := filepath.Abs(dir)
	if d.Workspace() != want {
		t.Fatalf("Workspace = %q, want %q", d.Workspace(), want)
	}
}

func TestShellInference(t *testing.T) {
	tests := []struct {
		shell    string
		wantName string
		wantArg  string
	}{
		{shell: "bash", wantName: "bash", wantArg: "-c"},
		{shell: "pwsh", wantName: "pwsh", wantArg: "-Command"},
		{shell: "cmd.exe", wantName: "cmd.exe", wantArg: "/C"},
	}
	for _, tt := range tests {
		t.Run(tt.shell, func(t *testing.T) {
			d, err := desktop.New(desktop.Options{Shell: tt.shell})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			defer d.Close()
			name, args := d.Shell()
			if name != tt.wantName || len(args) != 1 || args[0] != tt.wantArg {
				t.Fatalf("Shell = %q %v, want %q [%q]", name, args, tt.wantName, tt.wantArg)
			}
		})
	}
}

func TestCloseRejectsNewSandbox(t *testing.T) {
	d, err := desktop.New(desktop.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := d.NewSandbox(context.Background(), desktop.RunSpec{}); err == nil {
		t.Fatal("桌面关闭后不应再创建沙盒")
	}
}

func TestEnvAndTmpDirOverride(t *testing.T) {
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	if err := os.Mkdir(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := desktop.New(desktop.Options{
		TmpDir: tmp,
		Env:    []string{"A=1"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer d.Close()

	if got := d.Env(); len(got) != 1 || got[0] != "A=1" {
		t.Fatalf("Env = %v, want [A=1]", got)
	}
	if _, err := d.NewSandbox(context.Background(), desktop.RunSpec{Dir: dir}); err != nil {
		t.Fatalf("NewSandbox: %v", err)
	}
}
