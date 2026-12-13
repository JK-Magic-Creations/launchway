package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
)

// postgresPins is the pin file of the judge's database server.
const postgresPins = "tools/postgres.pins"

// pinImageProblems holds the pin file of the judge's database server to the image of the pipeline's test service: the
// tests meet the same server in the judge and in the pipeline, and a new image is a new pin.
func pinImageProblems(pipeline, pins []byte) []string {
	var doc struct {
		Containers map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"containers"`
	}
	if err := yaml.Unmarshal(pipeline, &doc); err != nil {
		return []string{pipelinePath + ": " + report.Text(err)}
	}
	image := doc.Containers["test-postgres"].Image
	if image == "" {
		return []string{pipelinePath + " has no test-postgres container with an image"}
	}
	var out []string
	lines := 0
	for line := range strings.Lines(string(pins)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		lines++
		if len(f) != 4 || f[2] != image {
			out = append(out, postgresPins+": the line "+strings.TrimSpace(line)+" does not pin "+image+", the image of the pipeline's test service")
		}
	}
	if lines == 0 {
		out = append(out, postgresPins+" pins no server")
	}
	return out
}

func TestPostgresPinsFollowThePipelinesImage(t *testing.T) {
	const pipeline = "containers:\n  test-postgres:\n    image: postgres:17@sha256:a\n"
	sum := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		pipeline, pins, want string
	}{
		"the same image":     {pipeline, "# c\n17 linux/amd64 postgres:17@sha256:a " + sum + "\n", ""},
		"another image":      {pipeline, "17 linux/amd64 postgres:17@sha256:b " + sum + "\n", "does not pin postgres:17@sha256:a"},
		"no line":            {pipeline, "# none\n", "pins no server"},
		"no service":         {"containers: {}\n", "17 linux/amd64 postgres:17@sha256:a " + sum + "\n", "no test-postgres container"},
		"a line of one word": {pipeline, "17\n", "does not pin"},
	} {
		got := strings.Join(pinImageProblems([]byte(c.pipeline), []byte(c.pins)), "\n")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestPostgresPinsFollowThePipelinesImageInRepository(t *testing.T) {
	root := testlib.Root(t)
	pipeline, err := os.ReadFile(filepath.Clean(filepath.Join(root, pipelinePath)))
	if err != nil {
		t.Fatal(err)
	}
	pins, err := os.ReadFile(filepath.Clean(filepath.Join(root, postgresPins)))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pinImageProblems(pipeline, pins) {
		t.Error(p)
	}
}
