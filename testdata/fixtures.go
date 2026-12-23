// Package fixtures provides the bundled synthetic CSV demo.
package fixtures

import (
	_ "embed"
	"strings"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

//go:embed claims.csv
var claims string

//go:embed remittances.csv
var remittances string

//go:embed authorizations.csv
var authorizations string

func SampleBatch() (triage.Batch, error) {
	return triage.ReadBatch(strings.NewReader(claims), strings.NewReader(remittances), strings.NewReader(authorizations))
}
