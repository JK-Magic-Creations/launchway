package blob_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
)

func TestTheKindsInCodeAreTheKindsDeclaredInTheQualityFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "quality", "blob-kinds.json"))
	if err != nil {
		t.Fatal(err)
	}
	var declared []blob.KindDecl
	if err = json.Unmarshal(raw, &declared); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(declared, blob.DefaultKinds()) {
		t.Errorf("quality/blob-kinds.json holds %+v, the code %+v", declared, blob.DefaultKinds())
	}
	for _, k := range declared {
		if k.Class == blob.ClassSecret || k.Class == blob.ClassPersonal || k.Class == blob.ClassCustomerContent {
			if !k.Encrypted {
				t.Errorf("the kind %s holds %s and is not encrypted", k.Kind, k.Class)
			}
		}
	}
}
