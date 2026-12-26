package proc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	shellPathTimeout = 3 * time.Second
	shellPathMarker  = "__PERCH_PATH__"
	// defaultPathExt is the extensions of programs on Windows when PATHEXT is
	// not set.
	defaultPathExt = ".COM;.EXE;.BAT;.CMD"
)

var cachedLoginShellPath = sync.OnceValue(loginShellPath)

// ToolPath returns the search path for developer tools. An app opened from the
// Dock, Finder, or Start menu inherits a short PATH without the folders where
// developers install their tools (such as Homebrew for git-lfs or language
// servers), so ToolPath expands PATH with the login shell's PATH and common
// platform tool folders.
func ToolPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return buildToolPath(os.Getenv("PATH"), cachedLoginShellPath(), runtime.GOOS, home, os.Getenv)
}

func buildToolPath(envPath string, shellPath string, goos string, home string, getenv func(string) string) string {
	folders := filepath.SplitList(envPath)
	folders = append(folders, filepath.SplitList(shellPath)...)
	folders = append(folders, toolFolders(goos, home, getenv)...)
	return strings.Join(uniqueFolders(folders), string(os.PathListSeparator))
}

// Env returns the current process environment with PATH expanded to ToolPath,
// followed by any extra KEY=VALUE entries.
func Env(extra ...string) []string {
	return mergeEnv(os.Environ(), ToolPath(), runtime.GOOS == "windows", extra...)
}

func mergeEnv(base []string, pathValue string, caseInsensitive bool, extra ...string) []string {
	env := make([]string, 0, len(base)+1+len(extra))
	for _, entry := range base {
		key, _, found := strings.Cut(entry, "=")
		if found && isPathKey(key, caseInsensitive) {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "PATH="+pathValue)
	env = append(env, extra...)
	return env
}

func isPathKey(key string, caseInsensitive bool) bool {
	if caseInsensitive {
		return strings.EqualFold(key, "PATH")
	}
	return key == "PATH"
}

// LookPath returns the full path of program on ToolPath, or an error wrapping
// exec.ErrNotFound when it cannot be found.
func LookPath(program string) (string, error) {
	if program == "" {
		return "", fmt.Errorf("find %q: %w", program, exec.ErrNotFound)
	}
	if filepath.IsAbs(program) {
		if isProgram(program) {
			return program, nil
		}
		return "", fmt.Errorf("find %s: %w", program, exec.ErrNotFound)
	}
	if strings.ContainsAny(program, `/\`) {
		return "", fmt.Errorf("find %s: %w", program, exec.ErrNotFound)
	}
	pathExt := os.Getenv("PATHEXT")
	if pathExt == "" {
		pathExt = defaultPathExt
	}
	for _, folder := range filepath.SplitList(ToolPath()) {
		// A relative folder of the search path would name a file of the project.
		if !filepath.IsAbs(folder) {
			continue
		}
		for _, name := range programNames(runtime.GOOS, program, pathExt) {
			if candidate := filepath.Join(folder, name); isProgram(candidate) {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("find %s: %w", program, exec.ErrNotFound)
}

// toolFolders are the folders where developers install tools on a platform,
// which the PATH of an app may lack. Those under home are left out without
// one, and those under a folder of the environment without it.
func toolFolders(goos string, home string, getenv func(string) string) []string {
	var folders []string
	under := func(base string, dirs ...string) {
		if base == "" {
			return
		}
		for _, dir := range dirs {
			folders = append(folders, filepath.Join(base, filepath.FromSlash(dir)))
		}
	}
	under(home, "go/bin", ".cargo/bin", ".local/bin", ".bun/bin", ".volta/bin", ".npm-global/bin", ".dotnet/tools")
	switch goos {
	case "windows":
		under(getenv("APPDATA"), "npm")
		under(getenv("LOCALAPPDATA"), "Microsoft/WinGet/Links")
		under(home, "scoop/shims")
		under(getenv("ProgramFiles"), "LLVM/bin", "Go/bin", "Git/cmd", "Git LFS")
	case "darwin":
		folders = append(folders, "/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/go/bin")
	default:
		folders = append(folders, "/usr/local/bin", "/usr/local/go/bin", "/snap/bin", "/home/linuxbrew/.linuxbrew/bin")
	}
	return folders
}

// loginShellPath asks the person's shell for its PATH, and is empty when the
// shell does not answer in time.
func loginShellPath() string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellPathTimeout)
	defer cancel()
	script := `printf '` + shellPathMarker + `%s` + shellPathMarker + `' "$PATH"`
	if filepath.Base(shell) == "fish" {
		script = `printf '` + shellPathMarker + `%s` + shellPathMarker + `' (string join : -- $PATH)`
	}
	output, err := CommandContext(ctx, shell, "-lc", script).Output()
	if err != nil {
		return ""
	}
	return parseLoginShellPath(string(output))
}

func parseLoginShellPath(output string) string {
	_, rest, ok := strings.Cut(output, shellPathMarker)
	if !ok {
		return ""
	}
	path, _, ok := strings.Cut(rest, shellPathMarker)
	if !ok {
		return ""
	}
	return strings.TrimSpace(path)
}

func uniqueFolders(folders []string) []string {
	seen := make(map[string]bool, len(folders))
	unique := make([]string, 0, len(folders))
	for _, folder := range folders {
		if folder != "" && !seen[folder] {
			seen[folder] = true
			unique = append(unique, folder)
		}
	}
	return unique
}

// programNames are the names a program's file may have: on Windows the name
// with each extension of pathExt, unless it has one of them already.
func programNames(goos string, program string, pathExt string) []string {
	if goos != "windows" {
		return []string{program}
	}
	extensions := strings.Split(strings.ToLower(pathExt), ";")
	if slices.Contains(extensions, strings.ToLower(filepath.Ext(program))) {
		return []string{program}
	}
	names := make([]string, 0, len(extensions))
	for _, extension := range extensions {
		if extension != "" {
			names = append(names, program+extension)
		}
	}
	return names
}

// isProgram reports whether a file can be run: one marked executable, or on
// Windows, which has no such mark, any file, its extension having been chosen
// from PATHEXT.
func isProgram(file string) bool {
	info, err := os.Stat(file)
	if err != nil || info.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode()&0o111 != 0
}
