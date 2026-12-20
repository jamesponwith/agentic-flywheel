package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestExpandPath(t *testing.T) {
	home, _ := os.UserHomeDir()
	t.Setenv("FLYWHEEL_WORKSPACE", "")
	tests := []struct {
		name, in, root, want string
	}{
		{"absolute is honoured as-is", "/opt/weird/place", "~/Workspace", "/opt/weird/place"},
		{"tilde expands", "~/elsewhere/repo", "", filepath.Join(home, "elsewhere/repo")},
		{"relative joins the root", "router", "/w", "/w/router"},
		{"root itself expands", "router", "~/Workspace", filepath.Join(home, "Workspace", "router")},
		{"empty stays empty", "", "/w", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := expandPath(tt.in, tt.root); got != tt.want {
				t.Errorf("expandPath(%q, %q) = %q, want %q", tt.in, tt.root, got, tt.want)
			}
		})
	}
}

func TestExpandPathUsesEnvWorkspace(t *testing.T) {
	t.Setenv("FLYWHEEL_WORKSPACE", "/env/ws")
	if got := expandPath("router", ""); got != "/env/ws/router" {
		t.Errorf("got %q, want /env/ws/router", got)
	}
}

func TestExpandPathEnvBeatsRosterRoot(t *testing.T) {
	// A committed workspace_root must not pin every machine to one layout.
	t.Setenv("FLYWHEEL_WORKSPACE", "/env/ws")
	if got := expandPath("router", "~/Workspace"); got != "/env/ws/router" {
		t.Errorf("got %q, want /env/ws/router", got)
	}
}

func TestLoadRosterExpandsPaths(t *testing.T) {
	// The committed roster must not need editing on a different machine.
	dir := t.TempDir()
	p := filepath.Join(dir, "roster.json")
	if err := os.WriteFile(p, []byte(`{
      "workspace_root": "/w",
      "caps": {"prs_per_night":1,"concurrent_builders":1,"repos_per_night":1},
      "repos": [{"name":"a","path":"a"},{"name":"b","path":"/abs/b"}],
      "agents": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoster(p)
	if err != nil {
		t.Fatal(err)
	}
	if r.Repos[0].Path != "/w/a" {
		t.Errorf("relative path = %q, want /w/a", r.Repos[0].Path)
	}
	if r.Repos[1].Path != "/abs/b" {
		t.Errorf("absolute path = %q, want it untouched", r.Repos[1].Path)
	}
}

// A roster that does not set github_owner must still work: every gh call in
// the fleet used to hardcode "jamesponwith" directly, so an unset field has
// to resolve to the same account rather than an empty, broken slug (fw-64x).
func TestLoadRosterDefaultsGitHubOwner(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "roster.json")
	if err := os.WriteFile(p, []byte(`{
      "caps": {"review_weight_per_night":8,"concurrent_builders":1,"repos_per_night":1},
      "repos": [{"name":"a","path":"a"}], "agents": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoster(p)
	if err != nil {
		t.Fatal(err)
	}
	if r.Repos[0].Owner != DefaultGitHubOwner {
		t.Errorf("owner = %q, want the default %q", r.Repos[0].Owner, DefaultGitHubOwner)
	}
}

// A roster naming a different owner must reach every repo — not just the
// ones a future per-repo override might add — so changing the account is a
// one-line edit here instead of a hunt through gh call sites (fw-64x).
func TestLoadRosterHonoursGitHubOwner(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "roster.json")
	if err := os.WriteFile(p, []byte(`{
      "github_owner": "some-org",
      "caps": {"review_weight_per_night":8,"concurrent_builders":1,"repos_per_night":1},
      "repos": [{"name":"a","path":"a"},{"name":"b","path":"b"}], "agents": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoster(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range r.Repos {
		if repo.Owner != "some-org" {
			t.Errorf("%s: owner = %q, want some-org", repo.Name, repo.Owner)
		}
	}
}

func TestCommittedRosterHasNoHostPaths(t *testing.T) {
	// This repo is public. A roster that hardcodes /home/<someone> publishes
	// the maintainer's username and only works on one machine.
	b, err := os.ReadFile("../../.flywheel/roster.json")
	if err != nil {
		t.Skip("roster not present")
	}
	if strings.Contains(string(b), "/home/") || strings.Contains(string(b), "/Users/") {
		t.Errorf("committed roster contains an absolute host path:\n%s", b)
	}
}

func TestCommittedRosterStillReportsItsCost(t *testing.T) {
	// resolved() REPLACES the default args when the roster supplies its own,
	// so a roster runner is free to drop the flag that carries total_cost_usd.
	// It did: the cost wiring landed in the Go default and the roster kept the
	// older argv, which would have run the whole first night UNMEASURED with
	// nothing failing. The instrument ADR 0001's cost test depends on cannot
	// be disabled by a config file nobody re-reads.
	b, err := os.ReadFile("../../.flywheel/roster.json")
	if err != nil {
		t.Skip("roster not present")
	}
	var r Roster
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	// parseRunReport reads Claude Code's report, so every claude profile must
	// keep the flag even when invoked through a small permission wrapper.
	runners := []Runner{r.Runner}
	for _, p := range r.Runners {
		if p.Provider == "claude" || p.Cmd == "claude" {
			runners = append(runners, p)
		}
	}
	for _, rn := range runners {
		if rn.Cmd == "" {
			continue // no override; the default already carries the flag
		}
		argv := strings.Join(rn.argv("x"), " ")
		for _, want := range DefaultRunner().Args {
			if strings.Contains(want, "{prompt}") || strings.Contains(argv, want) {
				continue
			}
			t.Errorf("roster runner drops %q from the default argv, so runs report no spend.\n"+
				"argv = %q\nIf the swapped-in agent reports cost another way, teach parseRunReport that shape "+
				"and update this test — do not just delete the flag.", want, argv)
		}
	}
}

func TestCommittedRosterRoutesTheFleet(t *testing.T) {
	// fw-lyv: routine work through llm-router to OpenCode Go, heavy work to
	// Claude Code directly, and ADR 0003's merge denial on both.
	r, err := LoadRoster("../../.flywheel/roster.json")
	if err != nil {
		t.Skipf("roster not loadable here: %v", err)
	}
	if r.Routing.Mechanical != "opencode-fast" || r.Routing.Default != "opencode" || r.Routing.Heavy != "claude" {
		t.Fatalf("routing = %+v, want mechanical opencode-fast, default opencode, heavy claude", r.Routing)
	}
	for _, profile := range []string{"claude", "opencode", "opencode-fast", "grok"} {
		if !slices.Contains(r.Runners[profile].UnsetEnv, "OPENCODE_API_KEY") {
			t.Errorf("%s runner does not scrub OPENCODE_API_KEY", profile)
		}
		if !slices.Contains(r.Runners[profile].UnsetEnv, "FLYWHEEL_BLACKBIRD_TOKEN") {
			t.Errorf("%s runner does not scrub the Blackbird token for its solo run", profile)
		}
	}
	if r.Runners["claude"].Provider != "claude" || r.Runners["opencode"].Provider != "opencode" {
		t.Errorf("runner provider profiles = claude:%q opencode:%q", r.Runners["claude"].Provider, r.Runners["opencode"].Provider)
	}
	if got := r.Runners["claude"].Cmd; got != "$FLYWHEEL_WORKSPACE/agentic-flywheel/tools/flywheel/claude-max-runner.sh" {
		t.Errorf("Claude Max runner = %q, want the permission wrapper", got)
	}
	if got := r.Runners["grok"].Cmd; got != "$FLYWHEEL_WORKSPACE/agentic-flywheel/tools/flywheel/opencode-router-runner.sh" {
		t.Errorf("Grok runner command = %q, want the router wrapper", got)
	}
	if got := strings.Join(r.Runners["grok"].Args, " "); !strings.Contains(got, "grok-4.7") {
		t.Errorf("Grok runner args = %q, want grok-4.7", got)
	}
	if got := r.Runners["opencode"].Cmd; got != "$FLYWHEEL_WORKSPACE/agentic-flywheel/tools/flywheel/opencode-router-runner.sh" {
		t.Errorf("OpenCode runner command = %q, want the key-scrubbing router wrapper", got)
	}
	for _, profile := range []string{"opencode", "opencode-fast", "grok"} {
		for _, secret := range []string{"ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"} {
			if !slices.Contains(r.Runners[profile].UnsetEnv, secret) {
				t.Errorf("%s runner does not scrub Claude credential %s", profile, secret)
			}
		}
	}
	for _, secret := range []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"} {
		if !slices.Contains(r.Runners["claude"].UnsetEnv, secret) {
			t.Errorf("Claude Max runner does not scrub alternate API routing %s", secret)
		}
	}
	if slices.Contains(r.Runners["claude"].UnsetEnv, "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Error("Claude Max runner strips its first-party OAuth credential")
	}
	b, err := os.ReadFile("../../tools/flywheel/opencode-router.jsonc")
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(b)
	var oc struct {
		Model            string   `json:"model"`
		EnabledProviders []string `json:"enabled_providers"`
		Provider         map[string]struct {
			Options struct {
				BaseURL string            `json:"baseURL"`
				Headers map[string]string `json:"headers"`
			} `json:"options"`
			Models map[string]struct {
				Name string `json:"name"`
				Cost struct {
					Input     float64 `json:"input"`
					Output    float64 `json:"output"`
					CacheRead float64 `json:"cache_read"`
				} `json:"cost"`
			} `json:"models"`
		} `json:"provider"`
		Permission struct {
			Bash              map[string]string `json:"bash"`
			ExternalDirectory string            `json:"external_directory"`
		} `json:"permission"`
	}
	if err := json.Unmarshal([]byte(cfg), &oc); err != nil {
		t.Fatalf("OpenCode runner config is not valid JSON: %v", err)
	}
	if got := oc.Provider["fleet-router"].Options.BaseURL; got != "http://127.0.0.1:8484/v1" {
		t.Errorf("fleet-router baseURL = %q, want the loopback router", got)
	}
	if got := oc.Provider["fleet-router"].Options.Headers["X-Opencode-Session"]; got != "{env:FLYWHEEL_RUN_ID}" {
		t.Errorf("OpenCode session header = %q, want the spawner run id", got)
	}
	if !slices.Equal(oc.EnabledProviders, []string{"fleet-router"}) {
		t.Errorf("enabled providers = %v, want only fleet-router", oc.EnabledProviders)
	}
	if strings.Contains(cfg, "OPENCODE_API_KEY") {
		t.Error("OpenCode runner config contains the subscription key instead of leaving it with the router")
	}
	for _, model := range []string{"kimi-k2.7-code", "glm-5.3-flash", "grok-4.7"} {
		if oc.Provider["fleet-router"].Models[model].Name == "" {
			t.Errorf("OpenCode runner config has no model %q", model)
		}
	}
	if got := oc.Provider["fleet-router"].Models["kimi-k2.7-code"].Cost; got.Input != 0.95 || got.Output != 4 || got.CacheRead != 0.19 {
		t.Errorf("Kimi Go API-equivalent prices = %+v, want input .95/output 4/cache-read .19 per million", got)
	}
	if got := oc.Provider["fleet-router"].Models["glm-5.3-flash"].Cost; got.Input != 0.15 || got.Output != 0.5 || got.CacheRead != 0.03 {
		t.Errorf("GLM Flash Go API-equivalent prices = %+v, want input .15/output .50/cache-read .03 per million", got)
	}
	// OpenCode reads neither .claude/settings.json nor --disallowed-tools;
	// deny external reads and publication in the profile itself.
	for _, p := range []string{"*", "git push*", "gh *", "git tag*"} {
		if oc.Permission.Bash[p] != "deny" {
			t.Errorf("opencode profile does not deny %q (ADR 0003): %s", p, cfg)
		}
	}
	if oc.Permission.ExternalDirectory != "deny" {
		t.Errorf("OpenCode external directories = %q, want deny", oc.Permission.ExternalDirectory)
	}
	// Order is the rule in OpenCode — the last match wins — so the catch-all
	// deny must precede every allow and every explicit publish denial.
	if strings.Index(cfg, `"*":"deny"`) > strings.Index(cfg, `"allow"`) ||
		strings.LastIndex(cfg, `"allow"`) > strings.Index(cfg, `"git push*"`) {
		t.Errorf("opencode bash rules are out of order: %s", cfg)
	}
}

func TestOpenCodeRunnerWarnsWhenFallbackIsDown(t *testing.T) {
	b, err := os.ReadFile("../../tools/flywheel/opencode-router-runner.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	for _, want := range []string{"FLEET_OLLAMA_URL", "FLEET_REQUIRE_FALLBACK", "Ollama fallback is cold"} {
		if !strings.Contains(script, want) {
			t.Errorf("OpenCode runner missing %q", want)
		}
	}
}

func TestRunnerRouting(t *testing.T) {
	r := Roster{
		Runners: map[string]Runner{"claude": {Cmd: "claude"}, "opencode": {Cmd: "opencode"}, "opencode-fast": {Cmd: "opencode"}},
		Routing: Routing{Mechanical: "opencode-fast", Default: "opencode", Heavy: "claude"},
	}
	tests := []struct {
		name   string
		labels []string
		want   string
	}{
		{"unlabelled is ordinary work", nil, "opencode"},
		{"w:1 mechanical work uses flash", []string{"w:1"}, "opencode-fast"},
		{"w:2 is ordinary work", []string{"w:2"}, "opencode"},
		{"w:3 is heavy", []string{"w:3"}, "claude"},
		{"an explicit label beats weight", []string{"w:3", "skill:opencode"}, "opencode"},
		{"an explicit fast label picks flash", []string{"w:2", "skill:opencode-fast"}, "opencode-fast"},
		{"skill:claude picks claude", []string{"w:1", "skill:claude"}, "claude"},
		{"an unrelated skill does not pick a runner", []string{"skill:go"}, "opencode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.runnerFor(Bead{Labels: tt.labels}); got != tt.want {
				t.Errorf("runnerFor = %q, want %q", got, tt.want)
			}
		})
	}
	if got := (Roster{}).runnerFor(Bead{Labels: []string{"w:3"}}); got != "" {
		t.Errorf("a roster without profiles routed to %q, want the legacy runner", got)
	}
}

func TestMatchIgnoresRunnerLabels(t *testing.T) {
	// skill:claude picks a runner; it must not decline the bead for want of a
	// builder that lists "claude" as a skill.
	r := Roster{
		Runners: map[string]Runner{"claude": {Cmd: "claude"}},
		Agents:  []Agent{{Name: "b", Role: "builder", Repos: []string{"*"}, Skills: []string{"go"}}},
	}
	if got := r.Match("builder", "x", Bead{Labels: []string{"skill:claude", "lang:go"}}); len(got) != 1 {
		t.Errorf("Match = %v, want the go builder", got)
	}
	if got := r.Match("builder", "x", Bead{Labels: []string{"skill:claude", "lang:py"}}); len(got) != 0 {
		t.Errorf("Match = %v, a real skill demand must still decline", got)
	}
}

func TestCheckRunnersRefuses(t *testing.T) {
	ok := map[string]Runner{"claude": {Cmd: "claude"}}
	tests := []struct {
		name string
		r    Roster
	}{
		{"default names an undeclared profile", Roster{Runners: ok, Routing: Routing{Default: "opencode"}}},
		{"heavy names an undeclared profile", Roster{Runners: ok, Routing: Routing{Heavy: "claud"}}},
		{"a credential in env", Roster{Runners: map[string]Runner{"o": {Cmd: "o", Env: map[string]string{"OPENCODE_API_KEY": "x"}}}}},
		{"a token in env", Roster{Runners: map[string]Runner{"o": {Cmd: "o", Env: map[string]string{"gh_token": "x"}}}}},
		{"a key inside a value", Roster{Runners: map[string]Runner{"o": {Cmd: "o", Env: map[string]string{"CFG": `{"apiKey":"sk-1"}`}}}}},
		{"re-arming a stripped GIT_DIR", Roster{Runners: map[string]Runner{"o": {Cmd: "o", Env: map[string]string{"GIT_DIR": "/x"}}}}},
		{"overriding the audit identity", Roster{Runners: map[string]Runner{"o": {Cmd: "o", Env: map[string]string{"FLYWHEEL_AGENT": "x"}}}}},
		{"unsetting the canonical project key", Roster{Runners: map[string]Runner{"o": {Cmd: "o", UnsetEnv: []string{"FLYWHEEL_PROJECT_KEY"}}}}},
		{"unsetting the audit identity", Roster{Runners: map[string]Runner{"o": {Cmd: "o", UnsetEnv: []string{"FLYWHEEL_AGENT"}}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.r.checkRunners(); err == nil {
				t.Error("accepted")
			}
		})
	}
	if err := (Roster{Runners: ok, Routing: Routing{Heavy: "claude", Mechanical: "claude"}}).checkRunners(); err != nil {
		t.Errorf("valid routing refused: %v", err)
	}
}

func TestQuotaHoldBindsOnlyClaude(t *testing.T) {
	// A Claude Max 429 must not idle OpenCode Go work, whose 429s llm-router
	// absorbs by failing over to Ollama.
	t.Setenv("FLYWHEEL_AGENT_CMD", "")
	if !(Runner{Cmd: "claude"}).holdsQuota() || !(Runner{}).holdsQuota() {
		t.Error("claude runner escaped the quota hold")
	}
	if !(Runner{Cmd: "/opt/homebrew/bin/claude"}).holdsQuota() {
		t.Error("claude by full path escaped the quota hold")
	}
	if !(Runner{Cmd: "tools/flywheel/claude-max-runner.sh", Provider: "claude"}).holdsQuota() {
		t.Error("Claude Max wrapper escaped the quota hold")
	}
	if (Runner{Cmd: "opencode"}).holdsQuota() {
		t.Error("opencode runner held by the Claude quota")
	}
}

func TestAgentCmdOverrideBypassesProfiles(t *testing.T) {
	// FLYWHEEL_AGENT_CMD swaps the command only. Grafting it onto a profile
	// ran `claude run --model ...` — another CLI's args and permissions.
	r := Roster{Runners: map[string]Runner{"opencode": {Cmd: "opencode", Args: []string{"run", "{prompt}"}}}}
	t.Setenv("FLYWHEEL_AGENT_CMD", "claude")
	if got := strings.Join(r.profile("opencode").argv("x"), " "); got != "-p x --output-format json" {
		t.Errorf("argv under override = %q, want the default runner's", got)
	}
}

func TestLoadRosterCanonicalisesSymlinkedPaths(t *testing.T) {
	// blackbird keys reservations by project_key. Two agents that resolve the
	// same repo differently — one through a symlink, one not — get different
	// keys and therefore never conflict, which is the failure reservations
	// exist to prevent, in its most dangerous form: silent (fw-wb2.9).
	dir := t.TempDir()
	real := filepath.Join(dir, "real-repo")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "via-symlink")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	p := filepath.Join(dir, "roster.json")
	if err := os.WriteFile(p, []byte(`{
      "caps": {"review_weight_per_night":8,"concurrent_builders":1,"repos_per_night":1},
      "repos": [{"name":"a","path":"`+link+`"}], "agents": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoster(p)
	if err != nil {
		t.Fatal(err)
	}
	wantReal, _ := filepath.EvalSymlinks(real)
	if r.Repos[0].Path != wantReal {
		t.Errorf("path = %q, want the resolved %q — a symlinked roster entry\n"+
			"would give builders a different project_key than the coordinator",
			r.Repos[0].Path, wantReal)
	}
}
