package lsp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/marukolibro/Perch/internal/proc"
)

// ErrNoInstallCommand reports a server without a managed install command.
var ErrNoInstallCommand = errors.New("no install command configured for this language server")

// InstallServer runs the server's configured install command using Perch's
// resolved developer PATH so tools installed via Homebrew, Go, npm, or rustup
// work even when launched from Finder/Dock.
func InstallServer(ctx context.Context, server Server) error {
	if strings.TrimSpace(server.Install) == "" {
		return fmt.Errorf("install %s: %w", server.Name, ErrNoInstallCommand)
	}
	var cmdName string
	var args []string
	if runtime.GOOS == "windows" {
		cmdName = "cmd"
		args = []string{"/C", server.Install}
	} else {
		cmdName = "/bin/sh"
		args = []string{"-c", server.Install}
	}
	cmd := proc.CommandContext(ctx, cmdName, args...)
	cmd.Env = append(os.Environ(), "PATH="+toolPath())
	output, err := cmd.CombinedOutput()
	if err != nil {
		detail := lastNonEmptyLine(string(output))
		if detail != "" {
			return fmt.Errorf("install %s (%s): %w: %s", server.Name, server.Install, err, detail)
		}
		return fmt.Errorf("install %s (%s): %w", server.Name, server.Install, err)
	}
	if !Installed(server) {
		return fmt.Errorf("install %s: command finished but %q was not found in PATH", server.Name, server.Program)
	}
	return nil
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}
