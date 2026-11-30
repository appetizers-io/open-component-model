package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReviewPR4173_F2_RehearseCommandParses checks that the "Rehearse before going live"
// command in the production guide is accepted by the performance suite's flag parser.
func TestReviewPR4173_F2_RehearseCommandParses(t *testing.T) {
	r := require.New(t)

	doc := filepath.Join("..", "..", "..", "..", "..", "..", "website", "content", "docs", "guides", "deploy",
		"configure-controller-for-production.md")
	f, err := os.Open(doc)
	r.NoError(err)
	t.Cleanup(func() { _ = f.Close() })

	var cmd string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); strings.HasPrefix(line, "go run ./test/performance") {
			cmd = line
			break
		}
	}
	r.NoError(sc.Err())
	r.NotEmpty(cmd, "guide has no 'go run ./test/performance' line")

	cmd = strings.ReplaceAll(cmd, "<your pipeline count>", "1000")
	args := strings.Fields(strings.TrimPrefix(cmd, "go run ./test/performance"))
	t.Logf("guide args: %v", args)

	_, err = parseFlags(args)
	r.NoError(err, "the guide's rehearse command is rejected by the performance suite")
}
