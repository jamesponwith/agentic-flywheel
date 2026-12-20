// The declared runner (ADR 0010). The fleet spawns "an agent", not a product.
package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Runner describes how to invoke an agent CLI. Declared in the roster so a
// different agent is a config edit rather than a code change.
type Runner struct {
	Cmd      string   `json:"cmd"`
	Args     []string `json:"args"`               // "{prompt}" is substituted
	Stdin    string   `json:"stdin"`              // "none" redirects /dev/null; anything else inherits
	Provider string   `json:"provider,omitempty"` // quota and report family; not a URL
	// Env is added to the builder's environment; LoadRoster refuses
	// credentials and anything that would override the spawner's own.
	Env      map[string]string `json:"env,omitempty"`
	UnsetEnv []string          `json:"unset_env,omitempty"` // provider credentials never cross runner boundaries
}

// Routing picks a runner profile per bead (fw-lyv). Heavy is for w:3 work, the
// beads ADR 0009 calls a new subsystem or hard to reverse; Default is for the
// rest. Either may be empty, meaning the legacy single `runner`.
type Routing struct {
	Default    string `json:"default,omitempty"`
	Mechanical string `json:"mechanical,omitempty"`
	Heavy      string `json:"heavy,omitempty"`
}

// runnerFor names the profile a bead runs under. An explicit `skill:<profile>`
// label wins — a human said so — then weight, then the default.
func (r Roster) runnerFor(b Bead) string {
	for _, want := range requiredSkills(b) {
		if _, ok := r.Runners[want]; ok {
			return want
		}
	}
	if Weight(b) >= MaxWeight && r.Routing.Heavy != "" {
		return r.Routing.Heavy
	}
	if Weight(b) <= 1 && r.Routing.Mechanical != "" {
		return r.Routing.Mechanical
	}
	return r.Routing.Default
}

// profile resolves a profile name to its runner. An unknown or empty name is
// the legacy single runner, which LoadRoster makes unreachable for a name the
// routing declares. FLYWHEEL_AGENT_CMD also means the legacy runner: it swaps
// the command, and a profile's args, env and permissions belong to its own.
func (r Roster) profile(name string) Runner {
	if p, ok := r.Runners[name]; ok && os.Getenv("FLYWHEEL_AGENT_CMD") == "" {
		return p
	}
	return r.Runner
}

// isClaude matches the command by name, so a full path or a FLYWHEEL_AGENT_CMD
// pointing at the same binary still gets the claude-only flags and the hold.
func (r Runner) isClaudeCLI() bool { return filepath.Base(r.resolved().Cmd) == "claude" }

// isClaude classifies a profile by its declared provider, or by the command
// for legacy single-runner rosters. A wrapper can execute Claude without
// changing its quota semantics, while a command override clears that profile.
func (r Runner) isClaude() bool {
	if r.Provider != "" {
		return r.Provider == "claude"
	}
	return r.isClaudeCLI()
}

// holdsQuota reports whether the account quota hold applies to this runner.
// The hold comes from api_error_status in Claude Code's JSON report, the only
// runner that states a reset time; OpenCode Go's 429s and 5xx are llm-router's
// to absorb by failing over to local Ollama.
// ponytail: one account-wide hold; key holds by profile when a second runner reports its own 429.
func (r Runner) holdsQuota() bool { return r.isClaude() }

// DefaultRunner is Claude Code, because that is what is installed here — but
// it is a default, not an assumption baked into the call site.
func DefaultRunner() Runner {
	// --output-format json makes the runner report total_cost_usd and its token
	// usage, which is what turns `fleet cost` from an instrument that measures
	// nothing into one the ADR 0001 cost test can actually use.
	return Runner{
		Cmd:   "claude",
		Args:  []string{"-p", "{prompt}", "--output-format", "json"},
		Stdin: "none",
	}
}

// resolved returns the runner with env overrides applied and defaults filled.
//
// FLYWHEEL_AGENT_CMD overrides the command everywhere — including in shell
// hooks, so one variable switches the whole flywheel to another agent.
func (r Runner) resolved() Runner {
	if r.Cmd == "" {
		r = DefaultRunner()
	}
	if env := os.Getenv("FLYWHEEL_AGENT_CMD"); env != "" {
		r.Cmd = env
		r.Provider = "" // a debug override may be a different CLI
	}
	r.Cmd = expandRunnerCommand(r.Cmd)
	if len(r.Args) == 0 {
		r.Args = DefaultRunner().Args
	}
	return r
}

// expandRunnerCommand lets shared roster profiles invoke tools installed in
// the workspace's agentic-flywheel checkout, regardless of which repo's
// worktree the builder is running in. The portable fallback matches the
// roster's default workspace root.
func expandRunnerCommand(cmd string) string {
	if strings.Contains(cmd, "$FLYWHEEL_WORKSPACE") {
		root := os.Getenv("FLYWHEEL_WORKSPACE")
		if root == "" {
			if home, err := os.UserHomeDir(); err == nil {
				root = filepath.Join(home, "Workspace")
			}
		}
		cmd = strings.ReplaceAll(cmd, "$FLYWHEEL_WORKSPACE", root)
	}
	cmd = os.ExpandEnv(cmd)
	if strings.HasPrefix(cmd, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			cmd = filepath.Join(home, cmd[2:])
		}
	}
	return cmd
}

// environment starts from the spawner's hermetic environment, removes every
// provider secret the selected runner must not inherit, then applies that
// runner's non-secret configuration. In particular, Claude Max never sees the
// OpenCode Go key, and OpenCode reaches Go only through the router process.
func (r Runner) environment(base []string) []string {
	unset := make(map[string]bool, len(r.UnsetEnv))
	for _, k := range r.UnsetEnv {
		unset[k] = true
	}
	for k := range r.Env {
		unset[k] = true
	}
	out := make([]string, 0, len(base)+len(r.Env))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !unset[k] {
			out = append(out, kv)
		}
	}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+r.Env[k])
	}
	return out
}

// argv renders the command line for a prompt. A runner whose args never
// mention {prompt} gets it appended, so a minimal `{"cmd": "myagent"}` still
// receives the work rather than silently running with no instructions.
func (r Runner) argv(prompt string) []string {
	r = r.resolved()
	out := make([]string, 0, len(r.Args)+1)
	found := false
	for _, a := range r.Args {
		if strings.Contains(a, "{prompt}") {
			found = true
			a = strings.ReplaceAll(a, "{prompt}", prompt)
		}
		out = append(out, a)
	}
	if !found {
		out = append(out, prompt)
	}
	return out
}

// quietStdin reports whether stdin must be /dev/null. Git hands a pre-push
// hook the ref list on stdin, which an agent CLI will read instead of its
// prompt — the bug that kept the review panel dead for its whole life.
func (r Runner) quietStdin() bool { return r.resolved().Stdin != "inherit" }
