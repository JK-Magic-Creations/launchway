package eval

import (
	"encoding/json"
	"os"
	"testing"
)

const vectorsFile = "../../../sdk/vectors/evaluation.json"

type vectorFile struct {
	Hashes []struct {
		Salt, Value string
		Bucket      int
	} `json:"hashes"`
	Cases []struct {
		Name    string  `json:"name"`
		Ruleset Ruleset `json:"ruleset"`
		Toggle  string  `json:"toggle"`
		Context Context `json:"context"`
		Expect  Result  `json:"expect"`
	} `json:"cases"`
}

// sameJSON compares two values by their JSON text, in which map keys are sorted: the form an SDK compares them in.
func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

func loadVectors(t testing.TB) vectorFile {
	t.Helper()
	b, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The evaluator gives every shared test vector's answer. The SDKs run the same file, unchanged.
func TestSharedEvaluationVectors(t *testing.T) {
	v := loadVectors(t)
	if len(v.Cases) < 80 || len(v.Hashes) == 0 {
		t.Fatalf("the vector file has %d cases and %d hashes", len(v.Cases), len(v.Hashes))
	}
	for _, h := range v.Hashes {
		if got := Bucket(h.Salt, h.Value); got != h.Bucket {
			t.Errorf("Bucket(%q, %q) = %d, the vectors say %d", h.Salt, h.Value, got, h.Bucket)
		}
	}
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got := Evaluate(&c.Ruleset, c.Toggle, c.Context)
			if !sameJSON(got, c.Expect) {
				t.Fatalf("got %+v, want %+v", got, c.Expect)
			}
			if d := Explain(&c.Ruleset, c.Toggle, c.Context); !sameJSON(d.Result, c.Expect) {
				t.Fatalf("Explain gave %+v, want %+v", d.Result, c.Expect)
			}
		})
	}
}

// Every toggle in the vectors is a definition that would be accepted, except the cases that are about a malformed ruleset on purpose,
// which the skipped names say.
func TestVectorToggleDefinitionsAreValid(t *testing.T) {
	skip := map[string]bool{
		"a loop of prerequisites is an error and serves the off value":              true,
		"semver: a stored value that is not a version is not matched by not either": true,
		"semver: a stored value with a bad build is not matched by not either":      true,
		"an empty rollout is an error and serves the off value":                     true,
		"weights that do not add up: past the last edge the last share serves":      true,
		"a segment of more than 5000 keys, negated, is an error and never a match":  true,
		"a segment rule of more than 20 clauses, negated, is an error":              true,
		"a segment that names another segment is an error":                          true,
		"a kill switch serves its safe value on an evaluation error":                true,
		"a kill switch serves its safe value when a prerequisite is missing":        true,
		"prerequisites: 70 toggles evaluated is past the budget of 64 and an error": true,
	}
	for _, c := range loadVectors(t).Cases {
		if skip[c.Name] {
			continue
		}
		for k, f := range c.Ruleset.Toggles {
			st := f.State
			if err := CheckState(f.Type, &st); err != nil {
				t.Errorf("%s: toggle %s: %v", c.Name, k, err)
			}
		}
		for n, s := range c.Ruleset.Segments {
			if err := CheckSegment(n, s); err != nil {
				t.Errorf("%s: segment %s: %v", c.Name, n, err)
			}
		}
	}
}
