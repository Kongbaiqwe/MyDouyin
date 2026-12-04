package dy

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestShareRound5RecipientScan(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute the share panel JavaScript fixture")
	}
	harness, err := os.ReadFile("testdata/share_round4.js")
	if err != nil {
		t.Fatal(err)
	}
	setup, _, ok := strings.Cut(string(harness), "(async () => {")
	if !ok {
		t.Fatal("missing end of the round 4 fixture setup")
	}
	scenarios, err := os.ReadFile("testdata/share_round5.js")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(setup, "/* SHARE_SCRIPT */", shareJS, 1) + string(scenarios)
	for _, scenario := range []string{"nested", "scan-avatar", "final-avatar"} {
		t.Run(scenario, func(t *testing.T) {
			cmd := exec.Command(node, "-", scenario)
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("share round 5 fixture: %v\n%s", err, out)
			}
			t.Logf("%s", out)
		})
	}
}
