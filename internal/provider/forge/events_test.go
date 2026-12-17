package forge

import "testing"

func TestGitHubRunStatus(t *testing.T) {
	cases := map[[2]string]string{
		{"queued", ""}:                   "pending",
		{"waiting", ""}:                  "pending",
		{"in_progress", ""}:              "running",
		{"completed", "success"}:         "success",
		{"completed", "failure"}:         "failed",
		{"completed", "timed_out"}:       "failed",
		{"completed", "startup_failure"}: "failed",
		{"completed", "cancelled"}:       "canceled",
		{"completed", "skipped"}:         "skipped",
	}
	for in, want := range cases {
		if got := GitHubRunStatus(in[0], in[1]); got != want {
			t.Errorf("GitHubRunStatus(%s, %s) = %s, attendu %s", in[0], in[1], got, want)
		}
	}
}
