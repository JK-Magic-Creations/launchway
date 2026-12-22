package role

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// pushableRefs are the namespaces the push of a client may write: branches, tags and notes. Every other name under refs/ is the
// server's, or nobody's.
func pushableRefs() []string { return []string{"refs/heads/", "refs/tags/", "refs/notes/"} }

// pushableOnly is the configuration that makes Git refuse each ref outside pushableRefs by itself, so that the rest of a push follows
// and an atomic push that has one moves nothing. The later of these settings wins, so each namespace that is written beats the one that
// hides everything under refs, and all of them beat the repository's own configuration.
func pushableOnly() []string {
	out := []string{"-c", "receive.hideRefs=refs"}
	for _, ns := range pushableRefs() {
		out = append(out, "-c", "receive.hideRefs=!"+strings.TrimSuffix(ns, "/"))
	}
	return out
}

// tellRefused says, ahead of Git's answer to a push, which names are taken when the push has one that is not: Git itself only says of
// such a ref that it is hidden. It says nothing to a client that did not ask for progress messages.
func tellRefused(w io.Writer, sideband bool, updates []RefUpdate) error {
	outside := func(u RefUpdate) bool {
		return !slices.ContainsFunc(pushableRefs(), func(ns string) bool { return strings.HasPrefix(u.Ref, ns) })
	}
	if !sideband || !slices.ContainsFunc(updates, outside) {
		return nil
	}
	msg := "\x02Only refs/heads/, refs/tags/ and refs/notes/ can be pushed here: every other name is refused.\n"
	_, err := fmt.Fprintf(w, "%04x%s", len(msg)+4, msg)
	return err
}
