package engine

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// atNow gives a change to a built-in account the server's clock, ahead of the caller's own options.
func (e *Engine) atNow(opts []store.ChangeOpt) []store.ChangeOpt {
	return append([]store.ChangeOpt{store.At(e.now().UnixMilli())}, opts...)
}

// sortCredentialSources runs at every start: it decides the source of the credentials that were made before it was
// recorded (see store.Env.SortCredentialSources), says in the audit trail and the log what it revoked, and warns of any
// name that a built-in account and a provider's person both hold. It changes nothing but unsorted rows.
func (e *Engine) sortCredentialSources() error {
	if !e.knows(schemaCredentialSource) {
		return nil
	}
	ctx := context.Background()
	rep, err := e.wall.env.SortCredentialSources(ctx)
	if err != nil {
		return fmt.Errorf("sorting the credentials by how they were made: %w", err)
	}
	if rep.Local+rep.Provider > 0 || len(rep.Revoked) > 0 {
		e.log.Info("sorted the credentials made before their source was recorded", "built_in_sign_in", rep.Local, "provider_or_service", rep.Provider, "names_revoked", len(rep.Revoked))
	}
	for _, r := range rep.Revoked {
		var parts []string
		for _, t := range r.Tokens {
			parts = append(parts, "token "+t.Name+" ("+t.ID+")")
		}
		for _, k := range r.Keys {
			parts = append(parts, "SSH key "+k.Name+" "+k.Fingerprint)
		}
		detail := fmt.Sprintf("%s in %s: a built-in account and a person of the identity provider have used this name, and nothing says whose each credential is, so %d sessions and these were revoked: %s. Both people make what they need again; one of them needs another name",
			r.Name, r.Base, r.Sessions, strings.Join(parts, "; "))
		e.log.Warn("credentials of an ambiguous name were revoked", "name", r.Name, "base", r.Base, "sessions", r.Sessions, "detail", detail)
		entry := AuditEntry{At: e.now().UnixMilli(), User: "system", Action: "user.credentials_revoked", Target: r.Name, Outcome: "ok", Detail: detail}
		var aerr error
		for try := 0; try < 3; try++ {
			if aerr = e.Audit(entry); aerr == nil {
				break
			}
			time.Sleep(time.Duration(try+1) * 50 * time.Millisecond)
		}
		if aerr != nil {
			e.log.Error("the audit entry for revoked credentials could not be written; the log line above is the record", "name", r.Name, "err", aerr)
		}
	}
	e.backfillMintedBy()
	clashes, err := e.wall.env.NameClashes(ctx)
	if err != nil {
		return err
	}
	for _, c := range clashes {
		e.log.Warn("a name is both a built-in account and a person of the identity provider: the provider's person is refused until one of them has another name",
			"name", c.Name, "base", c.Base)
	}
	return nil
}

var mintedFor = regexp.MustCompile(`(?:^|[,;] )for (service:[^ ,;]+)`)

// backfillMintedBy gives the tokens made for service accounts before the minter was recorded their minter, as far as the
// audit trail says (its newest 2000 entries of that kind). It changes only tokens that name none.
func (e *Engine) backfillMintedBy() {
	var before int64
	for page := 0; page < 4; page++ {
		es, err := e.AuditLog(AuditFilter{Action: "token.create", Before: before, Limit: 500})
		if err != nil || len(es) == 0 {
			return
		}
		for _, a := range es {
			before = a.ID
			if m := mintedFor.FindStringSubmatch(a.Detail); m != nil && a.Outcome == "ok" && a.User != "" {
				if err := e.ident().SetMintedBy(e.scope0(), m[1], a.Target, a.User); err != nil {
					e.log.Warn("recording who made a service token", "err", err)
					return
				}
			}
		}
	}
}
