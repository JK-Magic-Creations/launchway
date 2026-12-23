// Package oci is the plain parsing of the OCI distribution protocol: names, tags, digests, byte ranges and manifests. It keeps
// nothing and reaches nothing.
package oci

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The media types of the manifests the registry takes.
const (
	MediaManifest       = "application/vnd.oci.image.manifest.v1+json"
	MediaIndex          = "application/vnd.oci.image.index.v1+json"
	MediaDockerManifest = "application/vnd.docker.distribution.manifest.v2+json"
	MediaDockerList     = "application/vnd.docker.distribution.manifest.list.v2+json"
)

// MaxName is the longest name of a repository.
const MaxName = 255

var (
	namePattern = regexp.MustCompile(`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$`)
	tagPattern  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
)

// ValidName says s names a repository: segments of the OCI grammar between slashes, MaxName characters in all.
func ValidName(s string) bool { return len(s) <= MaxName && namePattern.MatchString(s) }

// ValidTag says s is a tag.
func ValidTag(s string) bool { return tagPattern.MatchString(s) }

// digestPrefix starts the one kind of digest the registry takes.
const digestPrefix = "sha256:"

// ParseDigest reads "sha256:" and 64 lower-case hexadecimal digits: the bytes of the sum, and whether s is such a digest.
func ParseDigest(s string) ([]byte, bool) {
	h, ok := strings.CutPrefix(s, digestPrefix)
	if !ok || len(h) != 64 || strings.ToLower(h) != h {
		return nil, false
	}
	sum, err := hex.DecodeString(h)
	return sum, err == nil
}

// Digest is the digest of a sum.
func Digest(sum []byte) string { return digestPrefix + hex.EncodeToString(sum) }

// ErrRange means a byte range that cannot be served from a content of its size.
var ErrRange = errors.New("oci: the range cannot be served")

// count reads a number of bytes: digits, not less than zero.
func count(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0
}

// Range reads a Range header against a content of size bytes: a single range, "a-b", "a-" or "-n". No header, or one this does
// not take apart (several ranges, another unit), is the whole content, as HTTP allows.
func Range(header string, size int64) (start, length int64, partial bool, err error) {
	spec, ok := strings.CutPrefix(header, "bytes=")
	from, to, dash := strings.Cut(spec, "-")
	if !ok || !dash || strings.Contains(spec, ",") {
		return 0, size, false, nil
	}
	if from == "" {
		n, valid := count(to)
		switch {
		case !valid:
			return 0, size, false, nil
		case n == 0 || size == 0:
			return 0, 0, false, ErrRange
		}
		n = min(n, size)
		return size - n, n, true, nil
	}
	first, ok := count(from)
	if !ok {
		return 0, size, false, nil
	}
	last := size - 1
	if to != "" {
		n, valid := count(to)
		if !valid || n < first {
			return 0, size, false, nil
		}
		last = min(n, last)
	}
	if first >= size {
		return 0, 0, false, ErrRange
	}
	return first, last - first + 1, true, nil
}

// Manifest is what the registry reads of a manifest: what it names.
type Manifest struct {
	MediaType string
	// Blobs are the config and the layers of an image; Children the manifests of an index.
	Blobs, Children []Descriptor
}

// Descriptor names a content.
type Descriptor struct {
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// ErrManifest means bytes that are not a manifest the registry takes.
var ErrManifest = errors.New("oci: not a manifest the registry takes")

// ParseManifest reads a manifest sent as mediaType (empty: the one it says it is). It takes an OCI or Docker version 2 image
// manifest or index, naming at most most contents.
func ParseManifest(body []byte, mediaType string, most int) (Manifest, error) {
	var doc struct {
		SchemaVersion int           `json:"schemaVersion"`
		MediaType     string        `json:"mediaType"`
		Config        *Descriptor   `json:"config"`
		Layers        []Descriptor  `json:"layers"`
		Manifests     *[]Descriptor `json:"manifests"`
	}
	// The reading that keeps nothing comes first: the one that does keeps what a list holds, so no list may be longer than a
	// manifest's may be.
	if !asWritten(body, max(most, otherList)) {
		return Manifest{}, ErrManifest
	}
	if err := json.Unmarshal(body, &doc); err != nil || doc.SchemaVersion != 2 {
		return Manifest{}, ErrManifest
	}
	mediaType = cmp.Or(mediaType, doc.MediaType)
	if cmp.Or(doc.MediaType, mediaType) != mediaType {
		return Manifest{}, ErrManifest
	}
	out := Manifest{MediaType: mediaType}
	switch mediaType {
	case MediaManifest, MediaDockerManifest:
		if doc.Config == nil || doc.Manifests != nil {
			return Manifest{}, ErrManifest
		}
		out.Blobs = append([]Descriptor{*doc.Config}, doc.Layers...)
	case MediaIndex, MediaDockerList:
		if doc.Manifests == nil || doc.Config != nil || doc.Layers != nil {
			return Manifest{}, ErrManifest
		}
		out.Children = *doc.Manifests
	default:
		return Manifest{}, ErrManifest
	}
	if len(out.Blobs)+len(out.Children) > most || !named(out.Blobs) || !named(out.Children) {
		return Manifest{}, ErrManifest
	}
	return out, nil
}

// written is how a name this reads of a manifest or of its descriptors is written, given one a decoder takes for it: a decoder
// folds letters as Unicode does, so that a long s is an s to it.
func written(key string) (string, bool) {
	for _, name := range [...]string{"schemaVersion", "mediaType", "config", "layers", "manifests", "digest", "size"} {
		if strings.EqualFold(name, key) {
			return name, true
		}
	}
	return "", false
}

// The bounds of the first reading: the most a list that is no list of descriptors may hold, when the setting is lower, and how
// deep one value may lie in another.
const (
	otherList = 100
	deepest   = 32
)

// asWritten says that the manifest holds no list of more than most values and no value deeper than one may lie, and that no
// object of it says one of the names this reads twice or in another case. A decoder takes either, and the last one wins;
// another reader of the same bytes may take the first, so the two would read different manifests.
func asWritten(body []byte, most int) bool {
	w := walker{dec: json.NewDecoder(bytes.NewReader(body)), most: most}
	return w.walk(0) == nil
}

// walker reads a manifest a token at a time, keeping nothing of it.
type walker struct {
	dec  *json.Decoder
	most int
}

// walk reads one value.
func (w walker) walk(depth int) error {
	token, err := w.dec.Token()
	if err != nil {
		return err
	}
	if depth > deepest {
		return ErrManifest
	}
	switch token {
	case json.Delim('{'):
		err = w.object(depth + 1)
	case json.Delim('['):
		for n := 0; err == nil && w.dec.More(); n++ {
			if n == w.most {
				return ErrManifest
			}
			err = w.walk(depth + 1)
		}
	default:
		return nil
	}
	if err != nil {
		return err
	}
	// The bracket that ends it.
	_, err = w.dec.Token()
	return err
}

// object reads the names and values of an object.
func (w walker) object(depth int) error {
	seen := map[string]bool{}
	for w.dec.More() {
		name, err := w.dec.Token()
		if err != nil {
			return err
		}
		key, ok := name.(string)
		if !ok {
			return ErrManifest
		}
		if want, read := written(key); read {
			if seen[want] || key != want {
				return ErrManifest
			}
			seen[want] = true
		}
		// Annotations hold names of their own, which this does not read.
		if key == "annotations" {
			var skip json.RawMessage
			err = w.dec.Decode(&skip)
		} else {
			err = w.walk(depth)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// named says every descriptor names a content: a digest and a size.
func named(list []Descriptor) bool {
	for _, d := range list {
		if _, ok := ParseDigest(d.Digest); !ok || d.Size < 0 {
			return false
		}
	}
	return true
}
