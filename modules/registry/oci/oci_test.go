package oci_test

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
)

func TestARepositoryNameIsSegmentsOfTheGrammarAndAtMost255Characters(t *testing.T) {
	for name, want := range map[string]bool{
		"app": true, "team/app/web": true, "a.b_c__d---e/f": true, "blobs/uploads/manifests/tags/referrers": true, strings.Repeat("a", 255): true,
		"": false, "App": false, "a//b": false, "/a": false, "a/": false, "a/.b": false, "a..b": false, "a___b": false, "a b": false, strings.Repeat("a", 256): false,
	} {
		if got := oci.ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestATagAndADigestAreTakenInTheirOneForm(t *testing.T) {
	for tag, want := range map[string]bool{"v1": true, "_x": true, "A.b-c": true, "": false, ".x": false, "-x": false, "a/b": false, "sha256:abc": false, strings.Repeat("a", 129): false} {
		if got := oci.ValidTag(tag); got != want {
			t.Errorf("ValidTag(%q) = %v, want %v", tag, got, want)
		}
	}
	good := "sha256:" + strings.Repeat("0a", 32)
	sum, ok := oci.ParseDigest(good)
	if !ok || oci.Digest(sum) != good {
		t.Errorf("ParseDigest(%q) = %x, %v", good, sum, ok)
	}
	for _, bad := range []string{"", "latest", "sha256:", good[:70], good + "0", "sha512:" + strings.Repeat("0a", 64), "sha256:" + strings.Repeat("0A", 32), "sha256:" + strings.Repeat("zz", 32)} {
		if _, ok := oci.ParseDigest(bad); ok {
			t.Errorf("ParseDigest(%q) took it", bad)
		}
	}
}

func TestOneByteRangeIsReadAndAnythingElseIsTheWholeContent(t *testing.T) {
	for header, want := range map[string]struct {
		start, length int64
		partial       bool
	}{
		"": {0, 10, false}, "bytes=2-4": {2, 3, true}, "bytes=2-": {2, 8, true}, "bytes=2-99": {2, 8, true}, "bytes=-3": {7, 3, true}, "bytes=-99": {0, 10, true},
		"bytes=0-1,3-4": {0, 10, false}, "lines=1-2": {0, 10, false}, "bytes=x-2": {0, 10, false}, "bytes=4-2": {0, 10, false}, "bytes=-x": {0, 10, false}, "bytes=3": {0, 10, false},
	} {
		start, length, partial, err := oci.Range(header, 10)
		if err != nil || start != want.start || length != want.length || partial != want.partial {
			t.Errorf("Range(%q) = %d, %d, %v, %v", header, start, length, partial, err)
		}
	}
	for header, size := range map[string]int64{"bytes=10-": 10, "bytes=-0": 10, "bytes=-1": 0} {
		if _, _, _, err := oci.Range(header, size); !errors.Is(err, oci.ErrRange) {
			t.Errorf("Range(%q, %d) = %v, want ErrRange", header, size, err)
		}
	}
}

func TestAManifestIsReadForWhatItNamesAndRefusedWhenItIsNotOne(t *testing.T) {
	d := `{"digest":"sha256:` + strings.Repeat("ab", 32) + `","size":3}`
	image := `{"schemaVersion":2,"config":` + d + `,"layers":[` + d + `,` + d + `]}`
	got, err := oci.ParseManifest([]byte(image), oci.MediaManifest, 3)
	if err != nil || len(got.Blobs) != 3 || got.Children != nil || got.MediaType != oci.MediaManifest {
		t.Errorf("an image manifest: %+v, %v", got, err)
	}
	index := `{"schemaVersion":2,"mediaType":"` + oci.MediaDockerList + `","manifests":[` + d + `]}`
	got, err = oci.ParseManifest([]byte(index), "", 3)
	if err != nil || len(got.Children) != 1 || got.Blobs != nil || got.MediaType != oci.MediaDockerList {
		t.Errorf("a list that says its own type: %+v, %v", got, err)
	}
	for name, c := range map[string][2]string{
		"no JSON":                       {"nope", oci.MediaManifest},
		"schema 1":                      {`{"schemaVersion":1,"config":` + d + `}`, oci.MediaManifest},
		"a type it does not take":       {image, "application/vnd.docker.distribution.manifest.v1+json"},
		"no type at all":                {image, ""},
		"a type that is not its own":    {index, oci.MediaIndex},
		"an image with no config":       {`{"schemaVersion":2,"layers":[]}`, oci.MediaManifest},
		"an image that lists manifests": {`{"schemaVersion":2,"config":` + d + `,"manifests":[]}`, oci.MediaManifest},
		"an index with layers":          {`{"schemaVersion":2,"manifests":[],"layers":[]}`, oci.MediaIndex},
		"an index with no manifests":    {`{"schemaVersion":2}`, oci.MediaIndex},
		"more than the most":            {`{"schemaVersion":2,"config":` + d + `,"layers":[` + d + `,` + d + `,` + d + `]}`, oci.MediaManifest},
		"a digest that is none":         {`{"schemaVersion":2,"config":{"digest":"x","size":1}}`, oci.MediaManifest},
		"a size below zero":             {`{"schemaVersion":2,"manifests":[{"digest":"sha256:` + strings.Repeat("ab", 32) + `","size":-1}]}`, oci.MediaIndex},
	} {
		if _, err := oci.ParseManifest([]byte(c[0]), c[1], 3); !errors.Is(err, oci.ErrManifest) {
			t.Errorf("%s: %v, want ErrManifest", name, err)
		}
	}
}

// A manifest that says a name twice, or in another case, is read differently by different readers: it is not taken.
func TestAManifestThatSaysANameTwiceOrInAnotherCaseIsRefused(t *testing.T) {
	const d = `{"mediaType":"m","digest":"sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08","size":4}`
	good := `{"schemaVersion":2,"config":` + d + `,"layers":[` + d + `],"annotations":{"Size":"a","size":"b"}}`
	if _, err := oci.ParseManifest([]byte(good), oci.MediaManifest, 10); err != nil {
		t.Fatalf("a sound manifest: %v", err)
	}
	for name, body := range map[string]string{
		"layers twice":            `{"schemaVersion":2,"config":` + d + `,"layers":[],"layers":[` + d + `]}`,
		"layers with a long s":    `{"schemaVersion":2,"config":` + d + `,"layers":[],"layerſ":[` + d + `]}`,
		"layers in another case":  `{"schemaVersion":2,"config":` + d + `,"Layers":[` + d + `]}`,
		"both cases":              `{"schemaVersion":2,"config":` + d + `,"layers":[],"LAYERS":[` + d + `]}`,
		"a digest twice":          `{"schemaVersion":2,"config":{"digest":"x","digest":"sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08","size":4}}`,
		"a size in another case":  `{"schemaVersion":2,"config":` + d + `,"layers":[{"digest":"sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08","Size":4}]}`,
		"the version in two ways": `{"schemaVersion":2,"SchemaVersion":2,"config":` + d + `}`,
	} {
		if _, err := oci.ParseManifest([]byte(body), oci.MediaManifest, 10); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestAManifestWithALongerListThanOneMayHaveIsRefusedWithoutBeingKept(t *testing.T) {
	body := []byte(`{"schemaVersion":2,"mediaType":"` + oci.MediaManifest + `","layers":[{}` + strings.Repeat(",{}", 1<<20) + `]}`)
	deep := []byte(`{"schemaVersion":2,"a":` + strings.Repeat("[", 100000) + strings.Repeat("]", 100000) + `}`)
	for name, manifest := range map[string][]byte{"long": body, "deep": deep} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := oci.ParseManifest(manifest, "", 1000); !errors.Is(err, oci.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
			t.Errorf("%s: %d bytes were taken to refuse it", name, used)
		}
	}
}
