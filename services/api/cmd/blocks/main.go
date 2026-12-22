// Command blocks reads a build plan from stdin and prints its blocks and what the model should fix.
// The AI service and the evals use it, so they check the same blocks that users get.
// A plan that cannot be built exits with 1 and the reason on stderr.
// "plan-blocks library" prints the saved builds the model may use instead.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/evyz/litematic-ai/services/api/internal/library"
	"github.com/evyz/litematic-ai/services/api/internal/plan"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "library" {
		entries, err := library.All()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	p, err := plan.Parse(data)
	if err != nil {
		return err
	}
	blueprint, err := plan.Build(p)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Problems []string     `json:"problems"`
		Preview  plan.Preview `json:"preview"`
	}{blueprint.Problems(), blueprint.Preview()})
}
