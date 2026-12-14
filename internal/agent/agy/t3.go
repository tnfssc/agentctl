package agy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tnfssc/agentctl/internal/agent"
	"github.com/tnfssc/agentctl/internal/config"
	"github.com/tnfssc/agentctl/internal/jsonc"
	"github.com/tnfssc/agentctl/internal/t3"
)

// T3 Code runs Antigravity as `<binary path> acp ...` with its own profile,
// and its settings let a provider instance name that binary. Pointing the
// default instance ("antigravity") at the launcher script gives T3 Code
// agentctl's route; T3 watches settings.json, so it applies without a
// restart.

// T3Plan is the backup owner and plan name for T3 Code's settings.
const T3Plan = "t3"

// t3Instance is T3 Code's default Antigravity instance id.
const t3Instance = "antigravity"

// T3SettingsPath is T3 Code's server settings file.
func T3SettingsPath() (string, error) {
	home, err := t3.Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "userdata", "settings.json"), nil
}

// T3Status is whether T3 Code runs Antigravity through agentctl.
type T3Status struct {
	On       bool // the instance's binary path is the launcher
	Disabled bool // the instance exists but is turned off in T3 Code
}

// T3Current reads T3 Code's settings.
func T3Current() (T3Status, error) {
	path, err := T3SettingsPath()
	if err != nil {
		return T3Status{}, err
	}
	src, err := agent.ReadFile(path)
	if err != nil {
		return T3Status{}, err
	}
	launcher, err := LauncherPath()
	if err != nil {
		return T3Status{}, err
	}
	var s T3Status
	s.On = jsonc.GetString(src, "providerInstances", t3Instance, "config", "binaryPath") == launcher
	if raw, ok, _ := jsonc.Get(src, "providerInstances", t3Instance, "enabled"); ok && string(raw) == "false" {
		s.Disabled = true
	}
	return s, nil
}

// PlanT3 prepares pointing T3 Code's Antigravity at the launcher (on) or
// back at the binary it used before (off). It records in st what off needs
// to restore.
func PlanT3(st *config.State, on bool) (agent.Plan, error) {
	path, err := T3SettingsPath()
	if err != nil {
		return agent.Plan{}, err
	}
	if _, err := os.Stat(filepath.Dir(path)); errors.Is(err, fs.ErrNotExist) {
		return agent.Plan{}, errors.New("T3 Code has not run on this machine yet; set it up with `agentctl t3 install`")
	}
	before, err := agent.ReadFile(path)
	if err != nil {
		return agent.Plan{}, err
	}
	launcher, err := LauncherPath()
	if err != nil {
		return agent.Plan{}, err
	}
	scriptBefore, err := agent.ReadFile(launcher)
	if err != nil {
		return agent.Plan{}, err
	}
	instance := []string{"providerInstances", t3Instance}
	binaryPath := []string{"providerInstances", t3Instance, "config", "binaryPath"}
	_, exists, err := jsonc.Get(before, instance...)
	if err != nil {
		return agent.Plan{}, fmt.Errorf("%s: %w", path, err)
	}
	current := jsonc.GetString(before, binaryPath...)
	plan := agent.Plan{Agent: T3Plan}
	var after, scriptAfter []byte

	if on {
		if scriptAfter, err = LauncherScript(); err != nil {
			return agent.Plan{}, err
		}
		after = before
		switch {
		case !exists:
			st.T3AgyCreated, st.T3AgyBinaryPath = true, ""
			after, err = jsonc.Set(before, map[string]any{
				"driver": "antigravity", "enabled": true, "config": map[string]any{"binaryPath": launcher},
			}, instance...)
		case current != launcher:
			st.T3AgyCreated, st.T3AgyBinaryPath = false, current
			after, err = jsonc.Set(before, launcher, binaryPath...)
		}
		if err != nil {
			return agent.Plan{}, fmt.Errorf("%s: %w", path, err)
		}
		if raw, ok, _ := jsonc.Get(after, "providerInstances", t3Instance, "enabled"); ok && string(raw) == "false" {
			plan.Warnings = append(plan.Warnings, "Antigravity is turned off in T3 Code; turn it on in Settings → Providers")
		}
	} else {
		after = before
		switch {
		case !exists || current != launcher:
		case st.T3AgyCreated:
			after, err = jsonc.Delete(before, instance...)
		case st.T3AgyBinaryPath == "":
			after, err = jsonc.Delete(before, binaryPath...)
		default:
			after, err = jsonc.Set(before, st.T3AgyBinaryPath, binaryPath...)
		}
		if err != nil {
			return agent.Plan{}, fmt.Errorf("%s: %w", path, err)
		}
		st.T3AgyCreated, st.T3AgyBinaryPath = false, ""
	}
	plan.Changes = []agent.Change{
		{Path: launcher, Before: scriptBefore, After: scriptAfter, Perm: 0o755, Agent: Name},
		{Path: path, Before: before, After: after, Perm: 0o600},
	}
	return plan, nil
}
