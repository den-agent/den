package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
)

// secretName is the form of a secret's name: an environment variable's,
// in capitals.
var secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// shellNames are variables bash or the loader read, which a secret may not
// set: a value there would change how every command runs.
var shellNames = []string{"PWD", "OLDPWD", "SHELL", "SHLVL", "IFS", "ENV", "BASH_ENV", "USER", "HOSTNAME", "PS1", "PS4", "CDPATH", "GLOBIGNORE"}

// checkSecrets is F-SEC-01's step 1: it says what is wrong with a
// turn's secrets, or "".
func checkSecrets(secrets []api.Secret) string {
	// 1.
	if len(secrets) == 0 {
		return "" // A1
	}
	if len(secrets) > api.MaxSecrets { // E1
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

// secretsSection is F-SEC-01's step 3: the `<secrets>` block; "" for a
// turn without secrets.
func secretsSection(secrets map[string]string) string {
	// 3.
	if len(secrets) == 0 {
		return ""
	}
	return render("secrets.tmpl", map[string]any{"Names": secretNames(secrets)})
}

// maxMaskedFile is the largest saved output file maskSaved rewrites.
const maxMaskedFile = 64 << 20

// maskSaved is F-SEC-01's step 5: it masks the long outputs the sandbox
// saved in the workspace (sandbox.OutDir). Files the model wrote are its
// own and left as they are. It reads only through an [os.Root], so a link
// the sandbox made cannot lead outside the directory, and it rewrites only
// regular files.
func maskSaved(workspaceDir string, m *agent.Masker) error {
	// 5.
	if m == nil {
		return nil
	}
	dir := filepath.Join(workspaceDir, strings.TrimPrefix(sandbox.OutDir, sandbox.Workspace+"/"))
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err // E2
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

// turnSecrets are a turn's secrets as they stand: the request's, then
// the values a guard's answer or a source's result hid (R-GRD-02,
// R-SEC-04). A subagent started later has them, an egress ask names
// them, and the saved workspace is masked with them. A sandbox of the
// turn gets a hidden value before its next command (envOf): a sandbox
// runs one request at a time, so a value a call's result hides cannot
// reach the sandbox while the command that made the call runs.
type turnSecrets struct {
	log    *slog.Logger
	adding sync.Mutex // held while one list's values are added, from check to commit
	mu     sync.Mutex
	values map[string]string
	first  map[string]string                    // the request's, which every sandbox starts with
	has    map[*sandbox.Sandbox]map[string]bool // the values past first each sandbox has
}

func newTurnSecrets(values map[string]string, log *slog.Logger) *turnSecrets {
	return &turnSecrets{values: maps.Clone(values), first: maps.Clone(values), has: map[*sandbox.Sandbox]map[string]bool{}, log: log}
}

// all returns the turn's secrets as they stand; nil for none.
func (s *turnSecrets) all() map[string]string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.values) == 0 {
		return nil
	}
	return maps.Clone(s.values)
}

// names returns the names of the turn's secrets as they stand.
func (s *turnSecrets) names() []string {
	return secretNames(s.all())
}

// newValues checks list as a turn's secrets are checked, and returns
// those the turn has not yet.
func (s *turnSecrets) newValues(list []api.Secret) (map[string]string, error) {
	if p := checkSecrets(list); p != "" {
		return nil, errors.New(p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	added := map[string]string{}
	for _, x := range list {
		v, ok := s.values[x.Name]
		switch {
		case !ok:
			added[x.Name] = x.Value
		case v != x.Value:
			return nil, fmt.Errorf("secret %q: the turn has it with another value", x.Name)
		default:
		}
	}
	if n := len(s.values) + len(added); n > api.MaxSecrets {
		return nil, fmt.Errorf("secrets: %d in all, more than %d", n, api.MaxSecrets)
	}
	return added, nil
}

// errNoSecretSandbox is a list of values to hide with no sandbox to add
// them to.
var errNoSecretSandbox = errors.New("no sandbox to add secrets to")

// hide makes list's values secrets of the turn at once, and the turn's
// sandboxes get them before their next command: a source's result,
// whose command still runs. It returns the names the turn did not have.
func (s *turnSecrets) hide(list []api.Secret) ([]string, error) {
	s.adding.Lock()
	defer s.adding.Unlock()
	added, err := s.newValues(list)
	if err != nil {
		return nil, err
	}
	s.keep(nil, added)
	return secretNames(added), nil
}

// hideIn is hide for a text read once its command ended, a guard's: sb
// gets the values at once, and they are kept only once it has them.
func (s *turnSecrets) hideIn(ctx context.Context, list []api.Secret, sb *sandbox.Sandbox) error {
	s.adding.Lock()
	defer s.adding.Unlock()
	added, err := s.newValues(list)
	if err != nil || len(added) == 0 {
		return err
	}
	if sb == nil {
		return errNoSecretSandbox
	}
	if err := sb.AddEnv(ctx, added); err != nil {
		return fmt.Errorf("add secrets: %w", err)
	}
	s.keep(sb, added)
	return nil
}

// keep adds values to the turn's secrets, which sb, if set, has.
func (s *turnSecrets) keep(sb *sandbox.Sandbox, values map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	maps.Copy(s.values, values)
	if sb != nil {
		s.mark(sb, values)
	}
}

// mark records that sb has values; s.mu is held.
func (s *turnSecrets) mark(sb *sandbox.Sandbox, values map[string]string) {
	if s.has[sb] == nil {
		s.has[sb] = map[string]bool{}
	}
	for k := range values {
		s.has[sb][k] = true
	}
}

// started records the values a sandbox started with, such as a
// subagent's, which has those hidden before it started.
func (s *turnSecrets) started(sb *sandbox.Sandbox, values map[string]string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mark(sb, values)
}

// give adds to sb the turn's hidden values it does not have yet.
func (s *turnSecrets) give(ctx context.Context, sb *sandbox.Sandbox) error {
	s.mu.Lock()
	missing := map[string]string{}
	for k, v := range s.values {
		if _, ok := s.first[k]; !ok && !s.has[sb][k] {
			missing[k] = v
		}
	}
	s.mu.Unlock()
	if len(missing) == 0 {
		return nil
	}
	if err := sb.AddEnv(ctx, missing); err != nil {
		return fmt.Errorf("add hidden values: %w", err)
	}
	s.mu.Lock()
	s.mark(sb, missing)
	s.mu.Unlock()
	return nil
}

// envOf returns get, which first gives the sandbox the turn's hidden
// values it lacks (R-SEC-04).
func (s *turnSecrets) envOf(get func(context.Context) (*sandbox.Sandbox, error)) func(context.Context) (*sandbox.Sandbox, error) {
	if s == nil {
		return get
	}
	return func(ctx context.Context) (*sandbox.Sandbox, error) {
		sb, err := get(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.give(ctx, sb); err != nil {
			return nil, err
		}
		return sb, nil
	}
}
