package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallChainlink sets up the Chainlink environment.
// It creates ~/.chainlink/bin and provides instructions to add it to the PATH.
func InstallChainlink() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}

	binDir := filepath.Join(home, ".chainlink", "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return fmt.Errorf("failed to create bin directory: %w", err)
	}

	status("Created", sgrGreen, "bin directory %s", dim(binDir))

	shellConfig, err := shellConfigFor(runtime.GOOS, os.Getenv("SHELL"), home)
	if err != nil {
		return err
	}
	if shellConfig == "" {
		// Windows: the user PATH lives in the registry, not an rc file.
		changed, err := addToUserPath(binDir)
		if err != nil {
			fmt.Println()
			fmt.Println(bold("To add ChainLink to your PATH on Windows:"))
			fmt.Println("  1. Search for 'Edit environment variables for your account'")
			fmt.Println("  2. Under 'User variables', find Path and click 'Edit'")
			fmt.Printf("  3. Add a new entry: %s\n", cyan(binDir))
			return err
		}
		if !changed {
			status("Skipping", sgrBlue, "PATH update %s", dim("(already on your user PATH)"))
		} else {
			status("Updated", sgrGreen, "user PATH %s", dim("(added "+binDir+")"))
		}
		if !pathListContains(os.Getenv("PATH"), binDir) {
			hintf("Open a new terminal to use chainlink")
		}
		return nil
	}

	// Check if already in PATH
	if pathListContains(os.Getenv("PATH"), binDir) {
		status("Skipping", sgrBlue, "PATH update %s", dim("(already on PATH)"))
		return nil
	}

	// The PATH of this process is stale until the shell restarts, so also check
	// the rc file to avoid appending the same line on every run.
	if data, err := os.ReadFile(shellConfig); err == nil && mentionsDir(string(data), binDir) {
		status("Skipping", sgrBlue, "PATH update %s", dim("("+shellConfig+" already adds it)"))
		hintf("Restart your terminal or run: source %s", shellConfig)
		return nil
	}

	pathLine := fmt.Sprintf("\nexport PATH=\"%s:$PATH\"\n", binDir)

	f, err := os.OpenFile(shellConfig, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf("failed to open shell config %s: %w", shellConfig, err)
	}

	if _, err := f.WriteString(pathLine); err != nil {
		f.Close()
		return fmt.Errorf("failed to write to shell config: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to write to shell config: %w", err)
	}

	status("Updated", sgrGreen, "%s %s", shellConfig, dim("(added "+binDir+" to PATH)"))
	hintf("Restart your terminal or run: source %s", shellConfig)

	return nil
}

// shellConfigFor returns the rc file that should get the PATH line, or "" on
// Windows where the user is told how to edit PATH instead.
func shellConfigFor(goos, shell, home string) (string, error) {
	switch goos {
	case "darwin", "linux":
		name := filepath.Base(shell)
		switch {
		case strings.Contains(name, "zsh"):
			return filepath.Join(home, ".zshrc"), nil
		case goos == "darwin" && strings.Contains(name, "bash"):
			// Terminal.app starts login shells, which read the first of these
			// that exists. Creating .bash_profile when the user relies on
			// .profile would stop .profile from loading.
			for _, rc := range []string{".bash_profile", ".bash_login", ".profile"} {
				if p := filepath.Join(home, rc); fileExists(p) {
					return p, nil
				}
			}
			return filepath.Join(home, ".bash_profile"), nil
		default:
			return filepath.Join(home, ".bashrc"), nil
		}
	case "windows":
		return "", nil
	default:
		return "", fmt.Errorf("unsupported operating system: %s", goos)
	}
}

// pathListContains reports whether dir is exactly one of the entries in a
// PATH-style list.
func pathListContains(pathList, dir string) bool {
	dir = filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathList) {
		if entry != "" && filepath.Clean(entry) == dir {
			return true
		}
	}
	return false
}

// mentionsDir reports whether an rc file already adds dir to PATH: some
// uncommented line that sets PATH and contains dir as a whole path, so that
// "/x/.chainlink/bin-old" and "/x/.chainlink/bin/selene" don't count.
func mentionsDir(text, dir string) bool {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || !strings.Contains(line, "PATH") {
			continue
		}
		if lineMentionsDir(line, dir) {
			return true
		}
	}
	return false
}

func lineMentionsDir(line, dir string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], dir)
		if j < 0 {
			return false
		}
		rest := line[i+j+len(dir):]
		rest = strings.TrimPrefix(rest, "/") // ".../bin/:$PATH"
		if rest == "" || strings.ContainsRune(":\"' \t\r;", rune(rest[0])) {
			return true
		}
		i = i + j + 1
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// windowsPathContains reports whether dir is one of the entries in a Windows
// PATH value, which separates entries with ";", may quote them or end them
// with a backslash, may use %VARS%, and compares without case.
func windowsPathContains(pathList, dir string, getenv func(string) string) bool {
	want := normalizeWindowsPathEntry(dir, getenv)
	for entry := range strings.SplitSeq(pathList, ";") {
		if e := normalizeWindowsPathEntry(entry, getenv); e != "" && strings.EqualFold(e, want) {
			return true
		}
	}
	return false
}

func normalizeWindowsPathEntry(entry string, getenv func(string) string) string {
	entry = strings.Trim(strings.TrimSpace(entry), `"`)
	entry = expandWindowsEnv(entry, getenv)
	entry = strings.ReplaceAll(entry, "/", `\`)
	return strings.TrimRight(entry, `\`)
}

// expandWindowsEnv replaces %NAME% with its value, leaving unknown names as
// they are, the way Windows expands a REG_EXPAND_SZ value.
func expandWindowsEnv(s string, getenv func(string) string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			break
		}
		name := s[i+1 : i+1+j]
		b.WriteString(s[:i])
		if v := getenv(name); name != "" && v != "" {
			b.WriteString(v)
			s = s[i+j+2:]
		} else {
			b.WriteByte('%')
			s = s[i+1:]
		}
	}
	b.WriteString(s)
	return b.String()
}

// appendWindowsPath adds dir to the end of a Windows PATH value.
func appendWindowsPath(pathList, dir string) string {
	pathList = strings.TrimRight(pathList, ";")
	if strings.TrimSpace(pathList) == "" {
		return dir
	}
	return pathList + ";" + dir
}
