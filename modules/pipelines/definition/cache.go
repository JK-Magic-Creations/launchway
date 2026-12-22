package definition

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Caches and reports: what a step keeps between Flights and what it hands back to be read.

const (
	cacheNamePattern = `^[a-z0-9][a-z0-9._-]{0,63}$`
	maxCaches        = 10
	maxCachePaths    = 20
	maxCacheFiles    = 20
	maxCacheVersions = 10
	maxCacheText     = 256
	maxVersionRun    = 200
	htmlNamePattern  = `^[a-z0-9][a-z0-9._-]{0,63}$`
	maxHTMLReports   = 10
)

var (
	cacheNameRe = regexp.MustCompile(cacheNamePattern)
	htmlNameRe  = regexp.MustCompile(htmlNamePattern)
)

// Cache values of Cache.Fallback and Cache.Save.
const (
	FallbackNone   = "none"
	FallbackLatest = "latest"
	SaveSuccess    = "success"
	SaveAlways     = "always"
	SaveNever      = "never"
)

// Cache is a set of directories a step keeps between Flights. The entry's key is made of the files, the text and
// the versions here, and always of the runner's platform, the cache's name and the step's image digest.
type Cache struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
	Key   CacheKey `json:"key"`
	// Fallback is none or latest.
	Fallback string `json:"fallback"`
	// Save is success, always or never.
	Save      string `json:"save"`
	Sensitive bool   `json:"sensitive,omitempty"`
	Share     string `json:"share,omitempty"`
	// MaxAgeSeconds is 0 when the cache policy's own maximum applies.
	MaxAgeSeconds int `json:"max_age_seconds,omitempty"`
}

// CacheKey is what an entry's key is made of.
type CacheKey struct {
	Files    []string       `json:"files"`
	Text     string         `json:"text,omitempty"`
	Versions []CacheVersion `json:"versions"`
}

// CacheVersion is something the key depends on: the output of a command run in the step's image, or the contents
// of a file. Exactly one is set.
type CacheVersion struct {
	Run  string `json:"run,omitempty"`
	File string `json:"file,omitempty"`
}

func (p *parser) parseCaches(n *yaml.Node, at string) []Cache {
	out := []Cache{}
	if n.Kind != yaml.SequenceNode {
		if n.Kind != yaml.AliasNode && !isNull(n) {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be a list of caches, but this is %s", at, describe(n)), "write cache: [{ name: go, paths: [.cache/go], key: { files: [go.sum] } }]")
		}
		return out
	}
	if len(n.Content) > maxCaches {
		p.failLimit(n, at, "caches", fmt.Sprintf("the step has %d caches and the most allowed is %d", len(n.Content), maxCaches), "")
		return out
	}
	names := map[string]*yaml.Node{}
	for i, item := range n.Content {
		if c, ok := p.parseCache(item, index(at, i), names); ok {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Cache) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (p *parser) parseCache(item *yaml.Node, ip string, names map[string]*yaml.Node) (Cache, bool) {
	c := Cache{Paths: []string{}, Key: CacheKey{Files: []string{}, Versions: []CacheVersion{}}, Fallback: FallbackNone, Save: SaveSuccess}
	wrote := map[string]bool{}
	good := true
	if !p.object(item, ip, p.g.cache, func(name string, _, v *yaml.Node) {
		wrote[name] = true
		good = p.cacheField(&c, name, v, ip+"."+name, names) && good
	}) {
		return c, false
	}
	for _, need := range []string{"name", "paths", "key"} {
		if !wrote[need] {
			p.fail(item, ip+"."+need, CodeRequired, "a cache needs "+need, "write { name: go, paths: [.cache/go], key: { files: [go.sum] } }")
			good = false
		}
	}
	return c, good
}

// cacheField reads one key of a cache, and says whether it was accepted.
func (p *parser) cacheField(c *Cache, name string, v *yaml.Node, kp string, names map[string]*yaml.Node) bool {
	ok := true
	switch name {
	case "name":
		return p.cacheName(c, v, kp, names)
	case "paths":
		c.Paths = p.cachePaths(v, kp)
		return len(c.Paths) > 0
	case "key":
		return p.parseCacheKey(&c.Key, v, kp)
	case "fallback":
		c.Fallback, ok = p.oneOf(v, kp, FallbackNone, FallbackLatest)
	case "save":
		c.Save, ok = p.oneOf(v, kp, SaveSuccess, SaveAlways, SaveNever)
	case "sensitive":
		c.Sensitive, ok = p.boolean(v, kp)
	case "share":
		return p.cacheShare(c, v, kp)
	case "max_age":
		c.MaxAgeSeconds, ok = p.age(v, kp)
	}
	return ok
}

// oneOf reads a text that is one of the words.
func (p *parser) oneOf(v *yaml.Node, at string, words ...string) (string, bool) {
	text, good := p.text(v, at)
	if !good {
		return "", false
	}
	if !slices.Contains(words, text) {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not one of %s", text, strings.Join(words, ", ")), "")
		return text, false
	}
	return text, true
}

func (p *parser) cacheName(c *Cache, v *yaml.Node, at string, names map[string]*yaml.Node) bool {
	text, ok := p.text(v, at)
	switch {
	case !ok:
		return false
	case !cacheNameRe.MatchString(text):
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a valid cache name", text), "use lower-case letters, digits, dots, hyphens and underscores, at most 64 characters")
		return false
	case names[text] != nil:
		p.fail(v, at, CodeDuplicateKey, fmt.Sprintf("the cache %q is written twice in this step (the first is on line %d)", text, names[text].Line), "give each cache its own name")
		return false
	}
	c.Name, names[text] = text, v
	return true
}

func (p *parser) cacheShare(c *Cache, v *yaml.Node, at string) bool {
	text, ok := p.text(v, at)
	if !ok {
		return false
	}
	if !cacheNameRe.MatchString(text) {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a valid group name", text), "use lower-case letters, digits, dots, hyphens and underscores, at most 64 characters")
		return false
	}
	c.Share = text
	return true
}

// cachePaths reads the paths a cache keeps: at most 20, inside the workspace.
func (p *parser) cachePaths(n *yaml.Node, at string) []string {
	paths := p.patterns(n, at, true)
	if len(paths) > maxCachePaths {
		p.failLimit(n, at, "cache_paths", fmt.Sprintf("%s lists %d paths and the most allowed is %d", at, len(paths), maxCachePaths), "keep a parent directory")
		return []string{}
	}
	if len(paths) == 0 && !emptyList(n) {
		return []string{}
	}
	if emptyList(n) {
		p.fail(n, at, CodeRequired, "a cache needs at least one path", "list the directories to keep: paths: [.cache/go]")
	}
	return paths
}

func (p *parser) parseCacheKey(k *CacheKey, n *yaml.Node, at string) bool {
	good := true
	if !p.object(n, at, p.g.cacheKey, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		switch name {
		case "files":
			files := p.patterns(v, kp, true)
			if len(files) > maxCacheFiles {
				p.failLimit(v, kp, "cache_key_files", fmt.Sprintf("%s lists %d globs and the most allowed is %d", kp, len(files), maxCacheFiles), "")
				good = false
				return
			}
			k.Files = files
		case "text":
			text, ok := p.text(v, kp)
			switch {
			case !ok:
				good = false
			case len(text) > maxCacheText:
				p.failLimit(v, kp, "cache_key_text", fmt.Sprintf("the key text is %d bytes long and the longest allowed is %d", len(text), maxCacheText), "")
				good = false
			default:
				k.Text = text
			}
		case "versions":
			vs, ok := p.cacheVersions(v, kp)
			k.Versions, good = vs, good && ok
		}
	}) {
		return false
	}
	if good && len(k.Files) == 0 && k.Text == "" {
		p.fail(n, at, CodeRequired, "a cache key needs files, text or both", "write key: { files: [go.sum] }, so that a changed lock file is a new key")
		return false
	}
	return good
}

func (p *parser) cacheVersions(n *yaml.Node, at string) ([]CacheVersion, bool) {
	out := []CacheVersion{}
	if n.Kind != yaml.SequenceNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be a list, but this is %s", at, describe(n)), "write versions: [\"go version\", { file: .nvmrc }]")
		}
		return out, false
	}
	if len(n.Content) > maxCacheVersions {
		p.failLimit(n, at, "cache_key_versions", fmt.Sprintf("%s lists %d versions and the most allowed is %d", at, len(n.Content), maxCacheVersions), "")
		return out, false
	}
	good := true
	for i, item := range n.Content {
		ip := index(at, i)
		var v CacheVersion
		ok := true
		switch item.Kind {
		case yaml.ScalarNode:
			v.Run, ok = p.versionRun(item, ip)
		default:
			ok = p.object(item, ip, p.g.cacheVersion, func(name string, _, val *yaml.Node) {
				switch name {
				case "run":
					run, fine := p.versionRun(val, ip+".run")
					v.Run, ok = run, ok && fine
				case "file":
					files := p.patterns(val, ip+".file", true)
					if len(files) != 1 {
						ok = false
						if len(files) == 0 {
							return
						}
						p.fail(val, ip+".file", CodeValue, "file names one file or glob", "")
						return
					}
					v.File = files[0]
				}
			})
			if ok && (v.Run == "") == (v.File == "") {
				p.fail(item, ip, CodeValue, "a version has exactly one of run and file", "write { run: node --version } or { file: .nvmrc }")
				ok = false
			}
		}
		if ok {
			out = append(out, v)
		}
		good = good && ok
	}
	return out, good
}

func (p *parser) versionRun(n *yaml.Node, at string) (string, bool) {
	text, ok := p.text(n, at)
	switch {
	case !ok:
		return "", false
	case strings.TrimSpace(text) == "":
		p.fail(n, at, CodeRequired, "the command is empty", "")
		return "", false
	case len(text) > maxVersionRun:
		p.failLimit(n, at, "cache_version_run", fmt.Sprintf("the command is %d bytes long and the longest allowed is %d", len(text), maxVersionRun), "")
		return "", false
	case strings.ContainsAny(text, "\r\n"):
		p.fail(n, at, CodeValue, "the command is one line", "")
		return "", false
	}
	return text, true
}

// age reads an age of one number and one unit: 90m, 36h, 7d. It is from 1 hour to 365 days.
func (p *parser) age(n *yaml.Node, at string) (int, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return 0, false
	}
	if len(text) < 2 {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not an age", text), "write a number with one unit: 90m, 36h or 7d")
		return 0, false
	}
	num, err := strconv.Atoi(text[:len(text)-1])
	unit := map[byte]int{'m': 60, 'h': 3600, 'd': 86400}[text[len(text)-1]]
	if err != nil || num < 1 || unit == 0 || num > 1_000_000 {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not an age", text), "write a number with one unit: 90m, 36h or 7d")
		return 0, false
	}
	secs := num * unit
	if secs < 3600 || secs > 365*86400 {
		p.fail(n, at, CodeValue, fmt.Sprintf("an age is from 1 hour to 365 days, not %s", text), "")
		return 0, false
	}
	return secs, true
}
