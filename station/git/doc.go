// Package git materializes the repositories a pipeline step needs on the Station, and reads single files from them for planning. It
// runs the real git program through a Runner. The Station's Runner is made in cmd/station over kernel/proc.Stream and passed in, so
// this package starts no process itself and imports nothing that does.
//
// Credentials are references, never values. A Source names one ("file:deploy" or "inline:deploy"), and a Resolver returns its value.
// The value reaches git only in the environment of the git child, as the http extraHeader of the clone's origin (GIT_CONFIG_KEY_n and
// GIT_CONFIG_VALUE_n). It is never in a URL and never in argv. What git writes is masked, and every message this package returns is
// redacted, before either leaves the package.
//
// The exact bound: a credential's value lives in the git child's environment, which a process of the same user can read through
// /proc. That is the old product's floor. It is kept on purpose and stated here, so that no later change assumes the value is hidden.
//
// Known limit: the Station's streamed runner returns a command's standard error only when the command has ended, since kernel/proc's
// stream has no standard error writer. A long-running command therefore shows none of its error output until it ends.
package git
