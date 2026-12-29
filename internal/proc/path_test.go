package proc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestProgramNamesOnEachPlatform(t *testing.T) {
	cases := []struct {
		goos    string
		program string
		want    []string
	}{
		{"darwin", "gopls", []string{"gopls"}},
		{"linux", "gopls", []string{"gopls"}},
		{"windows", "gopls", []string{"gopls.exe", "gopls.cmd"}},
		{"windows", "tool.CMD", []string{"tool.CMD"}},
	}
	for _, test := range cases {
		if got := programNames(test.goos, test.program, ".EXE;.CMD"); !slices.Equal(got, test.want) {
			t.Errorf("%s %s: %v", test.goos, test.program, got)
		}
	}
}

func TestToolFoldersOnWindows(t *testing.T) {
	env := map[string]string{"APPDATA": "/appdata", "ProgramFiles": "/pf"}
	folders := toolFolders("windows", "/home", func(key string) string { return env[key] })
	for _, want := range []string{
		filepath.Join("/appdata", "npm"),
		filepath.Join("/home", "scoop", "shims"),
		filepath.Join("/home", "go", "bin"),
		filepath.Join("/pf", "Git", "cmd"),
		filepath.Join("/pf", "Git LFS"),
	} {
		if !slices.Contains(folders, want) {
			t.Errorf("%q is missing from %q", want, folders)
		}
	}
	if slices.Contains(folders, "/opt/homebrew/bin") {
		t.Errorf("Windows looks in Homebrew's folder: %q", folders)
	}
}

func TestToolFoldersOnDarwinIncludesHomebrew(t *testing.T) {
	folders := toolFolders("darwin", "/Users/alice", func(string) string { return "" })
	for _, want := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join("/Users/alice", ".local", "bin")} {
		if !slices.Contains(folders, want) {
			t.Errorf("%q is missing from %q", want, folders)
		}
	}
}

func TestMergeEnvReplacesPathAndAppendsExtra(t *testing.T) {
	got := mergeEnv([]string{"HOME=/home/a", "Path=C:\\Windows", "LANG=C"}, "C:\\Git;C:\\Windows", true, "GIT_OPTIONAL_LOCKS=0")
	want := []string{"HOME=/home/a", "LANG=C", "PATH=C:\\Git;C:\\Windows", "GIT_OPTIONAL_LOCKS=0"}
	if !slices.Equal(got, want) {
		t.Errorf("mergeEnv windows = %q, want %q", got, want)
	}

	gotUnix := mergeEnv([]string{"PATH=/usr/bin:/bin", "HOME=/Users/a"}, "/usr/bin:/opt/homebrew/bin", false)
	wantUnix := []string{"HOME=/Users/a", "PATH=/usr/bin:/opt/homebrew/bin"}
	if !slices.Equal(gotUnix, wantUnix) {
		t.Errorf("mergeEnv unix = %q, want %q", gotUnix, wantUnix)
	}
}

func TestParseLoginShellPathIgnoresProfileNoise(t *testing.T) {
	got := parseLoginShellPath("welcome banner\n" + shellPathMarker + "/opt/homebrew/bin:/usr/bin" + shellPathMarker + "\nbye\n")
	if got != "/opt/homebrew/bin:/usr/bin" {
		t.Errorf("parseLoginShellPath = %q", got)
	}
	if got := parseLoginShellPath("/usr/bin:/bin"); got != "" {
		t.Errorf("parseLoginShellPath without markers = %q, want empty", got)
	}
}

func TestLookPathFindsExecutableInToolFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", "")

	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "perch-test-tool"
	fileName := name
	if runtime.GOOS == "windows" {
		fileName += ".exe"
	}
	tool := filepath.Join(binDir, fileName)
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := LookPath(name)
	if err != nil {
		t.Fatalf("LookPath(%q): %v", name, err)
	}
	if got != tool {
		t.Errorf("LookPath(%q) = %q, want %q", name, got, tool)
	}
	if _, err := LookPath("perch-definitely-missing-tool"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("missing tool error = %v, want exec.ErrNotFound", err)
	}
	if _, err := LookPath("./" + fileName); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("relative path error = %v, want exec.ErrNotFound", err)
	}
	if !strings.Contains(ToolPath(), binDir) {
		t.Errorf("ToolPath() = %q, missing %q", ToolPath(), binDir)
	}
}
