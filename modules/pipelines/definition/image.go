package definition

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	hostPattern   = `^(localhost|\[[0-9a-fA-F:]+\]|[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*)(:[0-9]{1,5})?$`
	repoPattern   = `^[a-z0-9]+(([._]|__|-+)[a-z0-9]+)*$`
	tagPattern    = `^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`
	digestPattern = `^(sha256:[a-f0-9]{64}|sha512:[a-f0-9]{128})$`
)

var (
	hostRe   = regexp.MustCompile(hostPattern)
	repoRe   = regexp.MustCompile(repoPattern)
	tagRe    = regexp.MustCompile(tagPattern)
	digestRe = regexp.MustCompile(digestPattern)
)

// imageIssue is one thing wrong with an image reference.
type imageIssue struct {
	message, suggestion string
	limit               string
}

func imageFail(msg, hint string) (Image, *imageIssue) {
	return Image{}, &imageIssue{message: msg, suggestion: hint}
}

// parseImage reads an image reference. A reference must name its registry, and carry a digest or a tag, so
// that it can be matched to a registry the Organization connected and pinned to a digest when the step starts
// (decision 3, STN-7). A short name such as alpine:3.22 is refused: it silently means a public registry.
func parseImage(ref string, l Limits) (Image, *imageIssue) {
	if issue := checkImageText(ref, l); issue != nil {
		return Image{}, issue
	}
	name, digest, hasDigest := strings.Cut(ref, "@")
	if hasDigest && !digestRe.MatchString(digest) {
		return imageFail(fmt.Sprintf("%q is not a digest", digest), "a digest is sha256: followed by 64 hexadecimal characters, in lower case")
	}
	tag := ""
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name, tag = name[:i], name[i+1:]
		if !tagRe.MatchString(tag) {
			return imageFail(fmt.Sprintf("%q is not a valid tag", tag), "a tag is letters, digits, underscores, dots and hyphens, at most 128 characters")
		}
	}
	host, repo, ok := strings.Cut(name, "/")
	if !ok || !looksLikeHost(host) {
		return imageFail(fmt.Sprintf("%q does not say which registry the image comes from: a short name silently means a public registry, and an image must come from a registry the Organization connected", ref),
			"write the registry first, for example registry.example/"+withoutRegistry(name, tag, hasDigest))
	}
	if !hostRe.MatchString(host) {
		return imageFail(fmt.Sprintf("%q is not a registry address", host), "a registry address is a host name with an optional port, for example registry.example:5000")
	}
	if msg, hint := checkRepository(repo, ref); msg != "" {
		return imageFail(msg, hint)
	}
	if tag == "" && !hasDigest {
		return imageFail(fmt.Sprintf("%q names no tag and no digest, which would silently mean the tag latest", ref),
			"add a version tag, for example "+ref+":1.2, or pin a digest with @sha256:...")
	}
	img := Image{Ref: ref, Registry: host, Repository: repo, Tag: tag}
	if hasDigest {
		img.Digest, img.Pinned = digest, true
	}
	return img, nil
}

// checkImageText refuses a reference that is empty, too long, has spaces or is an address.
func checkImageText(ref string, l Limits) *imageIssue {
	switch {
	case ref == "":
		return &imageIssue{message: "the image is empty", suggestion: "write the registry, the repository and a tag or digest, for example registry.example/team/tool:1.2"}
	case len(ref) > l.ImageBytes:
		return &imageIssue{message: fmt.Sprintf("the image reference is %d bytes long and the longest allowed is %d", len(ref), l.ImageBytes), limit: "image_bytes"}
	case strings.ContainsAny(ref, " \t\r\n"):
		return &imageIssue{message: "an image reference has no spaces", suggestion: "write one reference such as registry.example/team/tool:1.2"}
	case strings.Contains(ref, "://"):
		return &imageIssue{message: fmt.Sprintf("%q is an address, not an image reference", ref), suggestion: "write the reference without the scheme: " + ref[strings.Index(ref, "://")+3:]}
	}
	return nil
}

// checkRepository checks the path of the repository, and returns what is wrong with it and what to write.
func checkRepository(repo, ref string) (msg, hint string) {
	for _, part := range strings.Split(repo, "/") {
		if repoRe.MatchString(part) {
			continue
		}
		lower := strings.ToLower(part)
		switch {
		case part == "":
			return "the repository path has an empty part", "remove the doubled or trailing slash"
		case lower != part && repoRe.MatchString(lower):
			return fmt.Sprintf("repository names are lower case, and %q is not", part), "write " + strings.ToLower(ref)
		}
		return fmt.Sprintf("%q is not a valid repository name", part), "use lower-case letters and digits, separated by single dots, underscores or hyphens"
	}
	return "", ""
}

func looksLikeHost(s string) bool {
	return s == "localhost" || strings.ContainsAny(s, ".:") || strings.HasPrefix(s, "[")
}

// withoutRegistry is the repository part of a short reference, to build a suggestion from.
func withoutRegistry(name, tag string, hasDigest bool) string {
	switch {
	case tag != "":
		return name + ":" + tag
	case hasDigest:
		return name + "@sha256:..."
	}
	return name + ":1.2"
}
