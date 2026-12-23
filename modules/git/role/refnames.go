package role

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// ServerRefs is the one namespace of refs that is the server's own: what it writes for itself, such as the merge a pull request run
// checks, lives there, and nothing a client sends writes or deletes it. Every other name under refs/ is the pusher's to write.
const ServerRefs = gitview.ServerRefs

const serverOwned = ServerRefs + " is the server's own: no push writes or deletes it"

// serverRefsClosed is the configuration that makes Git refuse each ref under ServerRefs by itself, so that the rest of a push
// follows. It beats the repository's own configuration.
func serverRefsClosed() []string {
	return []string{"-c", "receive.hideRefs=" + strings.TrimSuffix(ServerRefs, "/")}
}

// serverRef also takes the name of the namespace itself, which the hiding covers too.
func serverRef(u RefUpdate) bool {
	return u.Ref == strings.TrimSuffix(ServerRefs, "/") || strings.HasPrefix(u.Ref, ServerRefs)
}

// atomicRefused says why an atomic push that names a ref of the server's is refused whole, or "". Git refuses a hidden ref by itself
// before it moves the others together, so it would move them.
func atomicRefused(req pushRequest) string {
	if !req.atomic || !slices.ContainsFunc(req.updates, serverRef) {
		return ""
	}
	return serverOwned + ". This push asks for all or nothing and names one, so nothing was changed."
}

// tellRefused says, ahead of Git's answer to a push, why a ref of the server's is refused: Git itself only says of such a ref that it
// is hidden. It says nothing to a client that did not ask for progress messages.
func tellRefused(w io.Writer, sideband bool, updates []RefUpdate) error {
	if !sideband || !slices.ContainsFunc(updates, serverRef) {
		return nil
	}
	msg := "\x02" + serverOwned + ".\n"
	_, err := fmt.Fprintf(w, "%04x%s", len(msg)+4, msg)
	return err
}
