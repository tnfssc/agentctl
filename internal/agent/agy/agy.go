// Package agy routes the Antigravity CLI (Google's `agy`) to its own login
// or to a proxy. agy takes a gateway's address, key and model list only from
// its environment (AGY_LLM_GATEWAY_*), never from a file or a command, so
// agentctl edits none of agy's files: the route lives in agentctl's own
// agy.json and `agentctl agy` starts agy with the environment it describes.
// T3 Code's Antigravity provider gets the same by pointing its binary path
// at a launcher script that runs `agentctl agy`.
package agy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tnfssc/agentctl/internal/agent"
	"github.com/tnfssc/agentctl/internal/config"
	"github.com/tnfssc/agentctl/internal/proxy"
)

// Name is the agent's name on the command line, Title its name for people.
const (
	Name  = "agy"
	Title = "Antigravity"
)

// The variables agy reads an enterprise LLM gateway from. With them set it
// skips Google sign-in, sends Gemini-format requests to <url>/v1beta with
// the key as a bearer token, and offers exactly the listed models (the first
// is the default), in the terminal UI and in `agy acp` alike.
const (
	EnvURL    = "AGY_LLM_GATEWAY_URL"
	EnvKey    = "AGY_LLM_GATEWAY_API_KEY"
	EnvModels = "AGY_LLM_GATEWAY_MODELS"
)

// Route is what agy.json holds: the proxy and the models agy may use there,
// default first.
type Route struct {
	Proxy  string   `json:"proxy"`
	Models []string `json:"models"`
}

// RoutePath is agentctl's record of agy's route.
func RoutePath() (string, error) { return inConfig("agy.json") }

// LauncherPath is the script T3 Code runs as its Antigravity binary.
func LauncherPath() (string, error) { return inConfig("bin", "agy") }

func inConfig(elem ...string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{dir}, elem...)...), nil
}

// Load reads agy's route; nil means agy uses its own login.
func Load() (*Route, error) {
	path, err := RoutePath()
	if err != nil {
		return nil, err
	}
	b, err := agent.ReadFile(path)
	if err != nil || b == nil {
		return nil, err
	}
	var r Route
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &r, nil
}

// Status is agy's current route.
type Status struct {
	Route string // "local", a proxy name, or "custom" when the proxy is gone
	URL   string
	Model string
	Notes []string
}

// Current reads agy's route.
func Current(cfg *config.Config) (Status, error) {
	r, err := Load()
	if err != nil || r == nil {
		return Status{Route: agent.Local}, err
	}
	st := Status{Route: r.Proxy}
	if len(r.Models) > 0 {
		st.Model = r.Models[0]
	}
	p, ok := cfg.Proxies[r.Proxy]
	if !ok {
		st.Route = "custom"
		st.Notes = append(st.Notes, "proxy "+r.Proxy+" is no longer attached; route agy again")
		return st, nil
	}
	st.URL = p.URL
	return st, nil
}

// PlanUse prepares the change that routes agy to route ("local" or a proxy
// name). For a proxy, models are what agy may list there and model, if set,
// must be one of them.
func PlanUse(cfg *config.Config, route, model string, models []proxy.Model) (agent.Plan, error) {
	path, err := RoutePath()
	if err != nil {
		return agent.Plan{}, err
	}
	before, err := agent.ReadFile(path)
	if err != nil {
		return agent.Plan{}, err
	}
	plan := agent.Plan{Agent: Name, Route: route}
	if route == agent.Local {
		plan.Changes = []agent.Change{{Path: path, Before: before}}
		return plan, nil
	}
	p, err := cfg.Lookup(route)
	if err != nil {
		return agent.Plan{}, err
	}
	if err := gatewayURLOK(p.URL); err != nil {
		return agent.Plan{}, fmt.Errorf("%s: %w", route, err)
	}
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = m.ID
	}
	if len(ids) == 0 {
		return agent.Plan{}, fmt.Errorf("%s serves no models agy may use", route)
	}
	if model != "" && !slices.Contains(ids, model) {
		return agent.Plan{}, fmt.Errorf("%q is not available to agy on %s; choose one of: %s", model, route, strings.Join(ids, ", "))
	}
	prev, err := Load()
	if err != nil {
		return agent.Plan{}, err
	}
	if model == "" {
		// Keep the default across refreshes while the proxy still serves it.
		if prev != nil && len(prev.Models) > 0 && slices.Contains(ids, prev.Models[0]) {
			model = prev.Models[0]
		} else {
			model = ids[0]
		}
	}
	ordered := append([]string{model}, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == model })...)
	after, err := json.MarshalIndent(Route{Proxy: route, Models: ordered}, "", "  ")
	if err != nil {
		return agent.Plan{}, err
	}
	plan.Changes = []agent.Change{{Path: path, Before: before, After: append(after, '\n'), Perm: 0o600}}
	if prev == nil {
		plan.Warnings = append(plan.Warnings, "agy reads proxies only from its environment: start it with `agentctl agy`, "+
			"or `agentctl t3 antigravity on` for T3 Code. Plain `agy` keeps its own login.")
	}
	return plan, nil
}

// gatewayURLOK applies agy's own rule: a gateway must use https unless it
// runs on this machine.
func gatewayURLOK(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme == "https" {
		return nil
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return errors.New("agy only talks to a proxy over https unless it runs on this machine")
}

// Env is the environment `agentctl agy` adds for the route, given the
// proxy's key ("" for none).
func Env(cfg *config.Config, r *Route, key string) ([]string, error) {
	p, err := cfg.Lookup(r.Proxy)
	if err != nil {
		return nil, fmt.Errorf("agy is routed to %s: %w", r.Proxy, err)
	}
	base, err := proxy.NormalizeURL(p.URL)
	if err != nil {
		return nil, err
	}
	if key == "" {
		key = "agentctl-no-key" // agy insists on a key; a proxy without keys ignores it
	}
	return []string{EnvURL + "=" + base, EnvKey + "=" + key, EnvModels + "=" + strings.Join(r.Models, ",")}, nil
}

// Binary finds the real agy: on PATH, else where its installer puts it.
// agentctl's own launcher script is skipped, so a PATH that includes it
// can't make `agentctl agy` run itself.
func Binary() (string, error) {
	launcher, _ := LauncherPath()
	var candidates []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir != "" {
			candidates = append(candidates, filepath.Join(dir, "agy"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "agy"))
	}
	for _, c := range candidates {
		if launcher != "" && sameFile(c, launcher) {
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
	}
	return "", errors.New("the Antigravity CLI (agy) is not installed; see https://antigravity.google/docs/cli/install")
}

func sameFile(a, b string) bool {
	sa, err := os.Stat(a) //nolint:gosec // a PATH entry, only compared
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	return err == nil && os.SameFile(sa, sb)
}

// LauncherScript is the launcher's contents: it runs `agentctl agy` with the
// arguments T3 Code passes (`acp ...`, `--version`).
func LauncherScript() ([]byte, error) {
	exe, err := agent.HelperCommand()
	if err != nil {
		return nil, err
	}
	return []byte("#!/bin/sh\n# Written by agentctl: Antigravity CLI through agentctl's route (`agentctl status`).\n" +
		"exec " + shellQuote(exe) + " agy \"$@\"\n"), nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// LauncherInstalled reports whether the launcher script exists.
func LauncherInstalled() bool {
	path, err := LauncherPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
