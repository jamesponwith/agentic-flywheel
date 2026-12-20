package main

import (
	"strings"
	"testing"
)

func TestRunnerArgv(t *testing.T) {
	tests := []struct {
		name   string
		runner Runner
		want   string
	}{
		// The default now asks for JSON, because that is what carries
		// total_cost_usd — without it every run is unmeasured (retro 2026-08).
		{"default is claude, and asks for a cost report",
			Runner{}, "-p /flywheel-next x-1 --output-format json"},
		{"a different agent is a config edit, not a code change",
			Runner{Cmd: "opencode", Args: []string{"run", "{prompt}"}}, "run /flywheel-next x-1"},
		{"prompt can be embedded mid-argument",
			Runner{Cmd: "a", Args: []string{"--task={prompt}"}}, "--task=/flywheel-next x-1"},
		{"a runner that forgets {prompt} still receives the work",
			Runner{Cmd: "a", Args: []string{"--quiet"}}, "--quiet /flywheel-next x-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(tt.runner.argv("/flywheel-next x-1"), " ")
			if got != tt.want {
				t.Errorf("argv = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunnerEnvOverridesCommandEverywhere(t *testing.T) {
	// One variable switches the whole flywheel to another agent — including
	// shell hooks, which cannot read the roster.
	t.Setenv("FLYWHEEL_AGENT_CMD", "myagent")
	if got := (Runner{Cmd: "claude"}).resolved().Cmd; got != "myagent" {
		t.Errorf("cmd = %q, want myagent", got)
	}
	if got := (Runner{}).resolved().Cmd; got != "myagent" {
		t.Errorf("empty runner ignored the override: %q", got)
	}
	if got := (Runner{Cmd: "wrapper", Provider: "claude"}).resolved().Provider; got != "" {
		t.Errorf("command override retained provider %q", got)
	}
}

func TestRunnerCommandExpandsWorkspaceRoot(t *testing.T) {
	t.Setenv("FLYWHEEL_AGENT_CMD", "")
	t.Setenv("FLYWHEEL_WORKSPACE", "/workspace/james")
	r := Runner{Cmd: "$FLYWHEEL_WORKSPACE/agentic-flywheel/tools/flywheel/opencode-router-runner.sh"}
	if got, want := r.resolved().Cmd, "/workspace/james/agentic-flywheel/tools/flywheel/opencode-router-runner.sh"; got != want {
		t.Errorf("cmd = %q, want %q", got, want)
	}
}

func TestRunnerStdinDefaultsToQuiet(t *testing.T) {
	// Git hands a pre-push hook the ref list on stdin. An agent CLI reads it
	// instead of its prompt — the bug that kept the review panel dead.
	if !(Runner{}).quietStdin() {
		t.Error("default runner inherits stdin; that is the bug this exists to prevent")
	}
	if !(Runner{Cmd: "a", Stdin: ""}).quietStdin() {
		t.Error("unset stdin should be quiet, not inherited")
	}
	if (Runner{Cmd: "a", Stdin: "inherit"}).quietStdin() {
		t.Error("explicit inherit was ignored")
	}
}

func TestRunnerDefaultsFillPartialDeclarations(t *testing.T) {
	// A roster naming only a command must still work.
	r := Runner{Cmd: "myagent"}.resolved()
	if r.Cmd != "myagent" || len(r.Args) == 0 {
		t.Errorf("partial runner not filled: %+v", r)
	}
}

func TestRunnerEnvironmentScrubsProviderCredentials(t *testing.T) {
	r := Runner{
		Env:      map[string]string{"OPENCODE_CONFIG_CONTENT": "router config"},
		UnsetEnv: []string{"OPENCODE_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "FLYWHEEL_BLACKBIRD_TOKEN"},
	}
	got := strings.Join(r.environment([]string{
		"PATH=/bin", "OPENCODE_API_KEY=go-secret", "ANTHROPIC_API_KEY=api-secret", "ANTHROPIC_AUTH_TOKEN=auth-secret",
		"CLAUDE_CODE_OAUTH_TOKEN=oauth-secret",
		"FLYWHEEL_BLACKBIRD_TOKEN=bb-secret", "FLYWHEEL_AGENT=fleet/builder-claude",
		"FLYWHEEL_RUN_ID=fw-x-1",
	}), "\n")
	for _, secret := range []string{"OPENCODE_API_KEY=", "ANTHROPIC_API_KEY=", "ANTHROPIC_AUTH_TOKEN=", "CLAUDE_CODE_OAUTH_TOKEN=", "FLYWHEEL_BLACKBIRD_TOKEN="} {
		if strings.Contains(got, secret) {
			t.Errorf("runner environment retained %q", secret)
		}
	}
	for _, keep := range []string{"PATH=/bin", "FLYWHEEL_AGENT=fleet/builder-claude", "FLYWHEEL_RUN_ID=fw-x-1", "OPENCODE_CONFIG_CONTENT=router config"} {
		if !strings.Contains(got, keep) {
			t.Errorf("runner environment dropped %q", keep)
		}
	}
}

func TestRunnerProviderClassification(t *testing.T) {
	tests := []struct {
		name       string
		runner     Runner
		wantClaude bool
		wantCLI    bool
	}{
		{"direct Claude CLI", Runner{Cmd: "claude"}, true, true},
		{"Claude wrapper", Runner{Cmd: "tools/flywheel/claude-max-runner.sh", Provider: "claude"}, true, false},
		{"OpenCode Go", Runner{Cmd: "opencode", Provider: "opencode"}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.runner.isClaude(); got != tt.wantClaude {
				t.Errorf("isClaude = %v, want %v", got, tt.wantClaude)
			}
			if got := tt.runner.isClaudeCLI(); got != tt.wantCLI {
				t.Errorf("isClaudeCLI = %v, want %v", got, tt.wantCLI)
			}
		})
	}
}
