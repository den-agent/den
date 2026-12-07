package server

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/sandbox"
)

// secretName is the form of a secret's name: an environment variable's,
// in capitals.
var secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// shellNames are variables bash or the loader read, which a secret may not
// set: a value there would change how every command runs.
var shellNames = []string{"PWD", "OLDPWD", "SHELL", "SHLVL", "IFS", "ENV", "BASH_ENV", "USER", "HOSTNAME", "PS1", "PS4", "CDPATH", "GLOBIGNORE"}

// checkSecrets says what is wrong with a turn's secrets, or "".
func checkSecrets(secrets []api.Secret) string {
	if len(secrets) > api.MaxSecrets {
		return fmt.Sprintf("secrets: %d, more than %d", len(secrets), api.MaxSecrets)
	}
	seen := map[string]bool{}
	for _, s := range secrets {
		switch {
		case !secretName.MatchString(s.Name):
			return fmt.Sprintf("secret %q: a name is 1 to 64 capitals, digits or _, not starting with a digit", s.Name)
		case seen[s.Name]:
			return fmt.Sprintf("secret %q: named twice", s.Name)
		case reservedName(s.Name):
			return fmt.Sprintf("secret %q: den sets this variable", s.Name)
		case len(s.Value) < api.MinSecretBytes || len(s.Value) > api.MaxSecretBytes:
			return fmt.Sprintf("secret %q: its value is %d bytes; want %d to %d", s.Name, len(s.Value), api.MinSecretBytes, api.MaxSecretBytes)
		case strings.ContainsRune(s.Value, 0):
			return fmt.Sprintf("secret %q: its value holds a NUL byte", s.Name)
		}
		seen[s.Name] = true
	}
	return ""
}

// reservedName reports whether den or the shell sets name in a sandbox.
func reservedName(name string) bool {
	if strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "BASH_") || strings.HasPrefix(name, "AGENT_") {
		return true
	}
	if slices.Contains(shellNames, name) || slices.Contains(sandbox.EnvNames(), name) {
		return true
	}
	for _, m := range []map[string]string{packageEnv, egressEnv} {
		for k := range m {
			if strings.EqualFold(k, name) {
				return true
			}
		}
	}
	return false
}

// secretValues returns a turn's secrets by name; nil for none.
func secretValues(secrets []api.Secret) map[string]string {
	if len(secrets) == 0 {
		return nil
	}
	m := make(map[string]string, len(secrets))
	for _, s := range secrets {
		m[s.Name] = s.Value
	}
	return m
}

// secretNames returns the names of a turn's secrets, sorted.
func secretNames(secrets map[string]string) []string {
	names := make([]string, 0, len(secrets))
	for n := range secrets {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// secretsSection tells the model which variables hold secrets and how a
// hidden value looks; "" for a turn without secrets.
func secretsSection(secrets map[string]string) string {
	if len(secrets) == 0 {
		return ""
	}
	return render("secrets.tmpl", map[string]any{"Names": secretNames(secrets)})
}

// maxMaskedFile is the largest saved output file maskSaved rewrites.
const maxMaskedFile = 64 << 20

// maskSaved masks secrets in the long outputs the sandbox saved in the
// workspace (sandbox.OutDir), before the workspace is saved: the model
// reads them through bash, which masks what it shows, but the saved
// workspace would keep the values. Files the model wrote are its own and
// left as they are. It reads only through an [os.Root], so a link the
// sandbox made cannot lead outside the directory, and it rewrites only
// regular files.
func maskSaved(workspaceDir string, m *agent.Masker) error {
	if m == nil {
		return nil
	}
	dir := filepath.Join(workspaceDir, strings.TrimPrefix(sandbox.OutDir, sandbox.Workspace+"/"))
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxMaskedFile {
			return err
		}
		data, err := root.ReadFile(path)
		if err != nil {
			return err
		}
		masked, n := m.Mask(string(data))
		if n == 0 {
			return nil
		}
		return root.WriteFile(path, []byte(masked), info.Mode().Perm())
	})
}
