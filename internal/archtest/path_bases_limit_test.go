package archtest

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// One write of path bases holds a row for each step of a pipeline once its loops are expanded, and one for the
// pipeline as a whole. The store may not import the pipeline package, so the two numbers are tied here.
func TestPathBasesRowsFitAFullyExpandedPipeline(t *testing.T) {
	if store.PathBasesMaxRows != pipeline.MaxExpandedSteps+1 {
		t.Fatalf("store.PathBasesMaxRows = %d, want pipeline.MaxExpandedSteps+1 = %d", store.PathBasesMaxRows, pipeline.MaxExpandedSteps+1)
	}
}
