// Package lsp asks language servers where symbols are defined. Servers start
// when first needed and leave when idle, so that Perch costs nothing for
// languages that are not being read.
package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/marukolibro/Perch/internal/proc"
)

// ErrServerMissing reports a language server that is not installed.
var ErrServerMissing = errors.New("language server is not installed")

// Server describes a language server.
type Server struct {
	// Name identifies the server, and is the program people install.
	Name    string
	Program string
	Args    []string
	// Install is the command that installs the server.
	Install string
	// RootMarkers are files that mark the folder a server works from: the
	// nearest one above a file, inside the project. Without any, the server
	// works from the project.
	RootMarkers []string
	// InitializationOptions are passed to the server as it starts.
	InitializationOptions json.RawMessage
}

// findProgram returns the full path of a server's program.
func findProgram(server Server) (string, error) {
	program, err := proc.LookPath(server.Program)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", server.Program, ErrServerMissing)
	}
	return program, nil
}

// Installed reports whether a server's program can be found.
func Installed(server Server) bool {
	_, err := findProgram(server)
	return err == nil
}

// serverRoot returns the folder a server works from for a file of the project.
func serverRoot(project string, file string, markers []string) string {
	relative, err := filepath.Rel(project, filepath.Dir(file))
	if len(markers) == 0 || err != nil || !filepath.IsLocal(relative) {
		return project
	}
	for dir := filepath.Dir(file); dir != project; dir = filepath.Dir(dir) {
		for _, marker := range markers {
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return dir
			}
		}
	}
	return project
}
