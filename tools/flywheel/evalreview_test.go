// Tests for eval-review.sh with a fake claude on CLAUDE_BIN, so the scoring
// and the below-baseline refusal run under `go test -short` with no model.
package flywheel

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestEvalReviewScoresAgainstBaseline(t *testing.T) {
	script, err := filepath.Abs("eval-review.sh")
	if err != nil {
		t.Fatal(err)
	}
	// The judge is the call with --tools; it answers $VERDICT. The reviewer
	// call gets a canned report.
	fake := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(fake, []byte(`#!/usr/bin/env bash
cat >/dev/null
case " $* " in *" --tools "*) echo "$VERDICT"; echo reason ;; *) echo "a review" ;; esac
`), 0o755)

	tests := []struct {
		verdict string
		code    int
		score   string
	}{
		{"PASS", 0, `score: (\d+)/(\d+)`},
		{"FAIL", 1, `score: 0/\d+`},
		{"maybe PASS", 1, `score: 0/\d+`}, // only a leading PASS counts
	}
	for _, tt := range tests {
		t.Run(tt.verdict, func(t *testing.T) {
			c := exec.Command("bash", script)
			c.Env = append(os.Environ(), "CLAUDE_BIN="+fake, "VERDICT="+tt.verdict, "TMPDIR="+t.TempDir())
			out, _ := c.CombinedOutput()
			if got := c.ProcessState.ExitCode(); got != tt.code {
				t.Fatalf("exit %d, want %d:\n%s", got, tt.code, out)
			}
			m := regexp.MustCompile(tt.score).FindStringSubmatch(string(out))
			if m == nil {
				t.Fatalf("no %q in:\n%s", tt.score, out)
			}
			if len(m) == 3 && (m[1] != m[2] || m[1] == "0") {
				t.Fatalf("all-PASS run scored %s/%s", m[1], m[2])
			}
		})
	}
}
