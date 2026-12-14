package cli

import (
	"os"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/tnfssc/agentctl/internal/agent/agy"
	"github.com/tnfssc/agentctl/internal/config"
)

// newAgyCmd runs the Antigravity CLI with its route's environment. agy reads
// a proxy only from AGY_LLM_GATEWAY_*, so this is how a proxy route takes
// effect; the key is looked up now and never written anywhere.
func newAgyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "agy [agy arguments...]",
		Short: "Start the Antigravity CLI on its route (`agentctl use agy`)",
		Long: "Runs `agy` with every argument passed through. When agy is routed to a proxy, it gets the proxy's\n" +
			"address, key and model list in its environment, which is the only place agy reads them from; plain\n" +
			"`agy` keeps its own Google login. With agy on its own login this is just `agy`.",
		Example: `  agentctl agy
  agentctl agy -p "summarize this repo"
  agentctl agy --model gpt-6.1-sol`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			r, err := agy.Load()
			if err != nil {
				return err
			}
			bin, err := agy.Binary()
			if err != nil {
				return err
			}
			env := os.Environ()
			if r != nil {
				p, err := cfg.Lookup(r.Proxy)
				if err != nil {
					return err
				}
				key, err := p.ResolveKey(cmd.Context())
				if err != nil {
					return err
				}
				extra, err := agy.Env(cfg, r, key)
				if err != nil {
					return err
				}
				env = append(withoutGateway(env), extra...)
			}
			return syscall.Exec(bin, append([]string{bin}, args...), env) //nolint:gosec // the user's agy, their arguments
		},
	}
}

// withoutGateway drops gateway settings the caller's environment may carry,
// so the route's are the only ones agy sees.
func withoutGateway(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "AGY_LLM_GATEWAY_") {
			out = append(out, kv)
		}
	}
	return out
}
