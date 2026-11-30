package server

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed profiles.yaml
var profilesYAML []byte

// Profile is what a turn changes for its model. Models of different
// families, or generations of one, can work better with different tools
// or text; a profile holds that difference as data, picked by the model's
// id, so that a new model needs a line in profiles.yaml and an experiment
// that shows it, not a change to the code.
//
// A field is added here only when an experiment shows two families need
// different values of it.
type Profile struct {
	// Tools are the sandbox's tools a turn offers, by name: bash, and
	// optionally write and edit. nil means the default profile's.
	Tools []string `yaml:"tools"`
}

// Profiles returns den's profiles, from profiles.yaml, with the profiles
// in extra over them by key. extra is YAML of the same shape, or nil.
func Profiles(extra []byte) (map[string]Profile, error) {
	out := map[string]Profile{}
	for _, data := range [][]byte{profilesYAML, extra} {
		var m map[string]Profile
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("profiles: %w", err)
		}
		maps.Copy(out, m)
	}
	return out, checkProfiles(out)
}

func checkProfiles(profiles map[string]Profile) error {
	if profiles["default"].Tools == nil {
		return errors.New("profiles: default must set tools")
	}
	for _, key := range slices.Sorted(maps.Keys(profiles)) {
		if key == "" {
			return errors.New("profiles: a key is empty; the profile for every model is default")
		}
		tools := profiles[key].Tools
		if tools != nil && (!slices.Contains(tools, "bash") || slices.ContainsFunc(tools, func(n string) bool { return n != "bash" && n != "write" && n != "edit" })) {
			return fmt.Errorf("profiles: %s: tools %v: want bash, and optionally write and edit", key, tools)
		}
	}
	return nil
}

// profileFor returns the key and the profile of a model id: the longest
// key the id starts with, or "default".
func profileFor(profiles map[string]Profile, model string) (string, Profile) {
	key := "default"
	for k := range profiles {
		if k != "default" && strings.HasPrefix(model, k) && (key == "default" || len(k) > len(key)) {
			key = k
		}
	}
	return key, profile(profiles, key)
}

// profile returns the profile of a key, with default's values for the
// fields it leaves out.
func profile(profiles map[string]Profile, key string) Profile {
	p := profiles[key]
	if p.Tools == nil {
		p.Tools = profiles["default"].Tools
	}
	return p
}
