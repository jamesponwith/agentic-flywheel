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
[ "$VERDICT" = CRASH ] && exit 1
case " $* " in *" --tools  "*) printf '\n%s\nreason\n' "$VERDICT" ;; *) echo "a review" ;; esac
`), 0o755)

	tests := []struct {
		name    string
		verdict string
		args    []string
		code    int
		score   string
	}{
		{"all pass", "PASS", nil, 0, `score: (\d+)/(\d+)`},
		{"markdown pass counts", "**PASS**", nil, 0, `score: (\d+)/(\d+)`},
		{"all fail is below baseline", "FAIL", nil, 1, `score: 0/\d+`},
		{"only a leading PASS counts", "maybe PASS", nil, 1, `score: 0/\d+`},
		{"a subset reports without judging the baseline", "FAIL", []string{"03"}, 0, `score: 0/\d+`},
		{"no matching case is a broken run", "PASS", []string{"99"}, 2, `no case matches`},
		{"a failing claude is a broken run, not a regression", "CRASH", nil, 2, `run failed: reviewer`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := exec.Command("bash", append([]string{script}, tt.args...)...)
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
