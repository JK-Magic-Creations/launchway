package security

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func FuzzParsePartsList(f *testing.F) {
	for _, name := range sampleNames(f, "*.json") {
		f.Add(readFile(f, name))
	}
	for _, s := range []string{
		"",
		`{"bomFormat":"CycloneDX"}`,
		`{"bomFormat":"CycloneDX","components":[{"name":"a","group":"g","components":[{"name":"b","licenses":[{"expression":"MIT"}]}]}]}`,
		`{"bomFormat":"CycloneDX","components":[{"name":"a","name":"b"},[[[[]]]],{"name":"\u0000\u001b[1m"}]}`,
		`{"spdxVersion":"SPDX-2.3"}`,
	} {
		f.Add([]byte(s))
	}
	lim := PartsLimits{MaxComponents: 20, MaxDepth: 20, MaxNameBytes: 40}
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := ParsePartsList(context.Background(), data, lim)
		if err != nil {
			if errors.Is(err, ErrNotSBOM) && !strings.HasPrefix(said(err), "not a CycloneDX SBOM: ") {
				t.Errorf("error = %q", err)
			}
			checkPartsString(t, "error", said(err), 1000)
			return
		}
		checkPartsList(t, r, lim)
	})
}
