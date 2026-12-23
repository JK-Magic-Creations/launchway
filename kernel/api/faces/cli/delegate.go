package cli

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// delegate runs "delegate": it makes nothing. A delegation is a person's decision, made with a passkey that only a browser holds, so the
// command puts what was asked into one address and prints it; the page there says it again and asks for the passkey.
func (r *runner) delegate(rest []string) int {
	g := globals{}
	fs := newFlagSet()
	globalFlags(fs, &g)
	q := url.Values{}
	list := func(name, key, usage string) {
		fs.Func(name, usage, func(v string) error { q.Add(key, v); return nil })
	}
	list("area", "area", "an area: secrets or stations")
	list("secret", "secret", "a secret the delegation may decide about, as STORE:KEY, or for a vault entry vault/STORE:KEY or kubernetes/STORE:KEY")
	list("network", "network", "a network the token is used from, as an address and length")
	var token string
	var days int
	var everything, anywhere, irreversible bool
	fs.StringVar(&token, "token-id", "", "the id of the one API token")
	fs.BoolVar(&everything, "everything", false, "every area")
	fs.BoolVar(&anywhere, "anywhere", false, "the token may be used from any address")
	fs.BoolVar(&irreversible, "irreversible", false, "also what cannot be undone")
	fs.IntVar(&days, "days", 30, "how many days it lasts, 90 at most")
	args, err := parse(fs, rest, nil)
	if err != nil {
		return r.usageError(err)
	}
	if len(args) != 0 || token == "" || everything == q.Has("area") || anywhere == q.Has("network") {
		r.log.Error("delegate takes --token-id ID, then --everything or --area AREA, then --network ADDRESS/LENGTH or --anywhere; also --secret STORE:KEY (needed for secrets), --days N, --irreversible")
		return exitUsage
	}
	if why := secretsAsked(q, everything); why != "" {
		r.log.Error(why)
		return exitUsage
	}
	s, code := r.resolve(g)
	if code != exitOK {
		return code
	}
	if s.org == "" {
		r.log.Error("say which Organization: --org SLUG")
		return exitUsage
	}
	q.Set("organization", s.org)
	q.Set("token_id", token)
	q.Set("days", strconv.Itoa(days))
	for name, on := range map[string]bool{"everything": everything, "anywhere": anywhere, "irreversible": irreversible} {
		if on {
			q.Set(name, "1")
		}
	}
	link := strings.TrimSuffix(s.conn.server, "/") + "/delegate?" + q.Encode()
	scope := "for every pipeline of the Organization"
	if q.Has("secret") {
		scope += ", for these stores and keys and no others: " + strings.Join(q["secret"], ", ")
	}
	return r.say("Nothing is made yet. Open this address in a browser, read it, and confirm with your passkey:\n\n  " + link +
		"\n\nIt lasts " + strconv.Itoa(days) + " days, " + scope + ". If whatever holds the token is tricked, it can do all of this.\n" +
		"End it at any time: launchway access end-all-delegations\n")
}

// secretsAsked says what is wrong with the secrets named, or nothing.
func secretsAsked(q url.Values, everything bool) string {
	for _, s := range q["secret"] {
		store, key, ok := strings.Cut(s, ":")
		if kind, name, kinded := strings.Cut(store, "/"); kinded {
			if kind != "vault" && kind != "kubernetes" {
				return "a secret is written STORE:KEY, or for a vault entry vault/STORE:KEY or kubernetes/STORE:KEY"
			}
			store = name
		}
		if !ok || store == "" || key == "" {
			return "a secret is written STORE:KEY"
		}
		if strings.Contains(s, "*") {
			return "a named secret is one secret: no star"
		}
	}
	if (everything || slices.Contains(q["area"], "secrets")) && !q.Has("secret") {
		return "a delegation that covers secrets names each one: --secret STORE:KEY"
	}
	return ""
}
