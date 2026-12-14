package agy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tnfssc/agentctl/internal/agent"
	"github.com/tnfssc/agentctl/internal/config"
	"github.com/tnfssc/agentctl/internal/proxy"
	"github.com/tnfssc/agentctl/internal/testutil"
)

var models = []proxy.Model{{ID: "gpt-6.1-sol", OwnedBy: "openai"}, {ID: "gemini-3.1-pro", OwnedBy: "google"}}

func cfg(url string) *config.Config {
	return &config.Config{Proxies: map[string]config.Proxy{"spark": {URL: url}}}
}

func apply(t *testing.T, p agent.Plan) {
	t.Helper()
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
}

func TestRouteRoundTrip(t *testing.T) {
	testutil.Home(t)
	c := cfg("https://spark.example:8445/v1")

	p, err := PlanUse(c, "spark", "gemini-3.1-pro", models)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "agentctl agy") {
		t.Fatalf("a first route must say how to start agy: %v", p.Warnings)
	}
	apply(t, p)
	st, err := Current(c)
	if err != nil || st.Route != "spark" || st.Model != "gemini-3.1-pro" {
		t.Fatalf("status = %+v, %v", st, err)
	}

	// A refresh keeps the default and says nothing new.
	p, err = PlanUse(c, "spark", "", models)
	if err != nil || !p.Empty() || len(p.Warnings) != 0 {
		t.Fatalf("refresh: empty=%v warnings=%v err=%v\n%s", p.Empty(), p.Warnings, err, p.Diff())
	}

	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	env, err := Env(c, r, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{EnvURL + "=https://spark.example:8445", EnvKey + "=agentctl-no-key", EnvModels + "=gemini-3.1-pro,gpt-6.1-sol"}
	if strings.Join(env, "\n") != strings.Join(want, "\n") {
		t.Fatalf("env = %q", env)
	}

	p, err = PlanUse(c, agent.Local, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, p)
	if st, _ := Current(c); st.Route != agent.Local {
		t.Fatalf("after local: %+v", st)
	}
	path, _ := RoutePath()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("local must remove %s: %v", path, err)
	}
}

func TestPlanUseRefuses(t *testing.T) {
	testutil.Home(t)
	if _, err := PlanUse(cfg("https://spark.example"), "spark", "claude-opus-5-5", models); err == nil {
		t.Fatal("want an error for a model the proxy doesn't offer agy")
	}
	if _, err := PlanUse(cfg("https://spark.example"), "spark", "", nil); err == nil {
		t.Fatal("want an error when no model is usable")
	}
	if _, err := PlanUse(cfg("http://spark.lan:8317"), "spark", "", models); err == nil {
		t.Fatal("agy refuses plain http to another machine")
	}
	if _, err := PlanUse(cfg("http://127.0.0.1:8317"), "spark", "", models); err != nil {
		t.Fatalf("plain http on this machine is fine: %v", err)
	}
}

func TestBinarySkipsLauncher(t *testing.T) {
	home := testutil.Home(t)
	launcher, _ := LauncherPath()
	bin := filepath.Join(home, "tools", "agy")
	for _, p := range []string{launcher, bin} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Dir(launcher)+string(os.PathListSeparator)+filepath.Dir(bin))
	if got, err := Binary(); err != nil || got != bin {
		t.Fatalf("Binary() = %q, %v; want %q", got, err, bin)
	}
}

const t3Settings = `{
  "providerInstances": {
    "codex": {
      "driver": "codex",
      "enabled": true,
      "config": {
        "binaryPath": "codex"
      }
    }
  }
}
`

func TestT3RoundTrip(t *testing.T) {
	home := testutil.Home(t)
	t3 := testutil.T3(t, home)
	settings := filepath.Join(t3.Home, "userdata", "settings.json")
	cases := map[string]string{
		"no instance":      t3Settings,
		"custom binary":    strings.Replace(t3Settings, `"codex": {`, `"antigravity": {"driver": "antigravity", "config": {"binaryPath": "/opt/agy"}},`+"\n    \"codex\": {", 1),
		"automatic binary": strings.Replace(t3Settings, `"codex": {`, `"antigravity": {"driver": "antigravity", "enabled": false},`+"\n    \"codex\": {", 1),
		"no settings yet":  "",
	}
	for name, before := range cases {
		t.Run(name, func(t *testing.T) {
			if before == "" {
				_ = os.Remove(settings)
			} else if err := os.WriteFile(settings, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
			st := &config.State{}
			p, err := PlanT3(st, true)
			if err != nil {
				t.Fatal(err)
			}
			apply(t, p)
			s, err := T3Current()
			if err != nil || !s.On {
				t.Fatalf("on: %+v %v\n%s", s, err, p.Diff())
			}
			if name == "automatic binary" && (!s.Disabled || len(p.Warnings) != 1) {
				t.Fatalf("a disabled instance must be reported: %+v %v", s, p.Warnings)
			}
			launcher, _ := LauncherPath()
			script, err := os.ReadFile(launcher)
			if err != nil || !strings.Contains(string(script), `exec '/opt/bin/agentctl' agy "$@"`) {
				t.Fatalf("launcher: %v\n%s", err, script)
			}
			if info, _ := os.Stat(launcher); info.Mode().Perm()&0o100 == 0 {
				t.Fatalf("launcher must be executable: %v", info.Mode())
			}
			b, _ := os.ReadFile(settings)
			var parsed map[string]any
			if err := json.Unmarshal(b, &parsed); err != nil {
				t.Fatalf("settings must stay JSON: %v\n%s", err, b)
			}
			if again, err := PlanT3(st, true); err != nil || len(again.Changes) != 2 || !again.Empty() {
				t.Fatalf("on twice must change nothing: %v\n%s", err, again.Diff())
			}

			p, err = PlanT3(st, false)
			if err != nil {
				t.Fatal(err)
			}
			apply(t, p)
			after, _ := agent.ReadFile(settings)
			if want := before; name == "no settings yet" {
				if after != nil && strings.TrimSpace(string(after)) != "{}" {
					t.Fatalf("off must leave no instance behind:\n%s", after)
				}
			} else if string(after) != want {
				t.Fatalf("off must restore settings byte for byte:\n%s\nwant:\n%s", after, want)
			}
			if _, err := os.Stat(launcher); !os.IsNotExist(err) {
				t.Fatalf("off must remove the launcher: %v", err)
			}
		})
	}
}
