package api

import (
	"errors"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/store"
	"net/http"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/localauth"
)

// What an administrator does to built-in accounts: list them, invite a person
// (a one-time link, since there may be no e-mail), issue a reset link for a
// person who is locked out, change a role, turn an account off, sign it out
// everywhere or delete it. The last enabled administrator is protected, and
// with an identity provider beside the built-in accounts the last
// break-glass administrator goes only after a provider sign-in has worked.

type userView struct {
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	State        string `json:"state"` // invited, active, locked or disabled
	SecondFactor bool   `json:"second_factor"`
	BreakGlass   bool   `json:"break_glass"`
	LastLoginAt  int64  `json:"last_login_at"`
	CreatedAt    int64  `json:"created_at"`
}

func (s *Server) userViewOf(a *engine.LocalAccount) userView {
	state := "active"
	switch {
	case a.Disabled:
		state = "disabled"
	case a.PasswordHash == "":
		state = "invited"
	case a.LockedUntil > s.Now().UnixMilli():
		state = "locked"
	}
	return userView{Username: a.Username, DisplayName: a.DisplayName, Email: a.Email, Role: a.Role, State: state, SecondFactor: a.TOTPConfirmed,
		BreakGlass: a.BreakGlass, LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	if !s.localOn() {
		writeJSON(w, http.StatusOK, map[string]any{"users": []userView{}, "enabled": false})
		return
	}
	as, err := s.Engine.ListLocalAccounts()
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]userView, 0, len(as))
	for _, a := range as {
		out = append(out, s.userViewOf(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out, "enabled": true, "second_factor_rule": s.Auth.Local.SecondFactor})
}

type newUser struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Role        string `json:"role"`
}

func (s *Server) inviteUser(w http.ResponseWriter, r *http.Request) {
	if !s.localGuard(w, r) {
		return
	}
	var rq newUser
	if !decode(w, r, &rq) {
		return
	}
	name := strings.ToLower(strings.TrimSpace(rq.Username))
	role, err := auth.ParseRole(rq.Role)
	if !usernameRe.MatchString(name) || err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "give a user name of 3 to 40 letters, digits, dots, dashes or underscores, and a role of viewer, operator or admin", "code": "invalid"})
		return
	}
	now := s.Now().UnixMilli()
	id := identityFrom(r)
	if err := s.Engine.CreateLocalAccount(&engine.LocalAccount{Username: name, DisplayName: strings.TrimSpace(rq.DisplayName), Email: strings.TrimSpace(rq.Email),
		Role: role.String(), CreatedAt: now, CreatedBy: id.User}); err != nil {
		s.fail(w, err)
		return
	}
	s.issueLink(w, r, name, engine.LinkInvite, role.String(), inviteTTL.Milliseconds(), "invited "+name+" as "+role.String())
}

func (s *Server) issueLink(w http.ResponseWriter, r *http.Request, name, kind, role string, ttlMs int64, detail string) {
	token := localauth.NewInviteToken()
	now := s.Now().UnixMilli()
	if err := s.Engine.CreateLink(engine.Link{Hash: localauth.HashCode(token), Username: name, Kind: kind, Role: role, CreatedAt: now,
		CreatedBy: identityFrom(r).User, ExpiresAt: now + ttlMs}); err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"username": name, "path": "/accept?token=" + token, "expires_at": now + ttlMs,
		"next": "Send this link to the person by a channel you trust. It works once and is not shown again."})
}

func (s *Server) resetUser(w http.ResponseWriter, r *http.Request) {
	if !s.localGuard(w, r) {
		return
	}
	name := r.PathValue("name")
	a, err := s.Engine.LocalAccountByName(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.issueLink(w, r, name, engine.LinkReset, a.Role, resetTTL.Milliseconds(), "reset link for "+name)
}

type userChange struct {
	Role       *string `json:"role"`
	Disabled   *bool   `json:"disabled"`
	BreakGlass *bool   `json:"break_glass"`
	Confirm    string  `json:"confirm"`
}

// lastAdminRefusal explains why an account may not stop being an enabled
// administrator, or "" if it may.
func (s *Server) lastAdminRefusal(a *engine.LocalAccount, confirm string) string {
	if a.Role != auth.Admin.String() || a.Disabled {
		return ""
	}
	n, err := s.Engine.CountLocalAdmins()
	if err != nil || n > 1 {
		return ""
	}
	if !s.Auth.Local.Required {
		// An identity provider is the sign-in: the last built-in administrator
		// (the break-glass account) goes only when someone has said so, after a
		// provider sign-in has worked at least once.
		seen, _ := s.Engine.ProviderSignInSeen()
		if !seen {
			return "this is the last built-in administrator and no one has signed in through the identity provider yet; sign in through the provider first, to prove it works, then remove this account"
		}
		if confirm != "remove-break-glass" {
			return "this is the break-glass administrator, the way back in if the provider fails; send confirm: \"remove-break-glass\" to remove it anyway"
		}
		return ""
	}
	return "this is the last administrator; make another person an administrator first"
}

func (s *Server) changeUser(w http.ResponseWriter, r *http.Request) {
	if !s.localGuard(w, r) {
		return
	}
	name := r.PathValue("name")
	a, err := s.Engine.LocalAccountByName(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	var rq userChange
	if !decode(w, r, &rq) {
		return
	}
	refuse := func(msg string) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": msg, "code": "last_administrator", "next": "Add or keep another administrator, then try again."})
	}
	if rq.Role != nil {
		role, err := auth.ParseRole(*rq.Role)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if role != auth.Admin {
			if msg := s.lastAdminRefusal(a, rq.Confirm); msg != "" {
				refuse(msg)
				return
			}
		}
		if s.Auth.Local.secondFactorRequired(role.String()) && !a.TOTPConfirmed {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "that role needs a second factor and " + name + " has none", "code": "second_factor_required",
				"next": "Send them a reset link (it sets one up), then change the role."})
			return
		}
		if err := s.Engine.SetLocalRole(name, role.String(), s.adminKept(rq.Confirm)); err != nil {
			if errors.Is(err, store.ErrLastAdmin) {
				refuse("this is the last administrator; make another person an administrator first")
				return
			}
			s.fail(w, err)
			return
		}
		s.audit(r, identityFrom(r).User, "user.role", "ok", name+": "+a.Role+" to "+role.String())
	}
	if rq.Disabled != nil {
		if *rq.Disabled {
			if msg := s.lastAdminRefusal(a, rq.Confirm); msg != "" {
				refuse(msg)
				return
			}
		}
		var gone store.Revoked
		if err := s.Engine.SetLocalDisabled(name, *rq.Disabled, s.adminKept(rq.Confirm), store.Reporting(&gone)); err != nil {
			if errors.Is(err, store.ErrLastAdmin) {
				refuse("this is the last administrator; make another person an administrator first")
				return
			}
			s.fail(w, err)
			return
		}
		s.audit(r, identityFrom(r).User, "user.disabled", "ok", name)
		if *rq.Disabled {
			s.auditRevoked(r, name, "was disabled", gone)
		}
	}
	if rq.BreakGlass != nil {
		if err := s.Engine.SetLocalBreakGlass(name, *rq.BreakGlass); err != nil {
			s.fail(w, err)
			return
		}
	}
	a, _ = s.Engine.LocalAccountByName(name)
	writeJSON(w, http.StatusOK, s.userViewOf(a))
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.localGuard(w, r) {
		return
	}
	name := r.PathValue("name")
	a, err := s.Engine.LocalAccountByName(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	var rq userChange
	if !decode(w, r, &rq) {
		return
	}
	if msg := s.lastAdminRefusal(a, rq.Confirm); msg != "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": msg, "code": "last_administrator", "next": "Add or keep another administrator, then try again."})
		return
	}
	var gone store.Revoked
	if err := s.Engine.DeleteLocalAccount(name, s.adminKept(rq.Confirm), store.Reporting(&gone)); err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "this is the last administrator; make another person an administrator first", "code": "last_administrator", "next": "Add or keep another administrator, then try again."})
			return
		}
		s.fail(w, err)
		return
	}
	s.auditRevoked(r, name, "was deleted", gone)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) signOutUser(w http.ResponseWriter, r *http.Request) {
	if !s.localGuard(w, r) {
		return
	}
	name := r.PathValue("name")
	if _, err := s.Engine.LocalAccountByName(name); err != nil {
		s.fail(w, err)
		return
	}
	n, err := s.Engine.EndUserSessions(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ended": n})
}

// adminKept is the option that makes a change refuse, in its own transaction, to leave the Organization with no enabled
// administrator: always, unless an identity provider is the sign-in and the caller confirmed removing the break-glass one.
func (s *Server) adminKept(confirm string) store.ChangeOpt {
	if !s.Auth.Local.Required && confirm == "remove-break-glass" {
		return func(*store.ChangeOpts) {}
	}
	return store.KeepAnAdmin()
}

// auditRevoked records what a person's account taking leave of the Organization (disabled or deleted) ended, as the
// database deleted it, and everything of theirs that was not ended and an administrator should review. Secrets are
// never in it.
func (s *Server) auditRevoked(r *http.Request, name, what string, gone store.Revoked) {
	who := identityFrom(r).User
	var parts []string
	if len(gone.Tokens) > 0 {
		var ts []string
		for _, t := range gone.Tokens {
			x := fmt.Sprintf("%s (%s", t.Name, t.ID)
			if t.Role != "" {
				x += ", role cap " + t.Role
			}
			if t.LastUsed > 0 {
				x += ", last used " + time.UnixMilli(t.LastUsed).UTC().Format(time.RFC3339) + " from " + t.LastUsedFrom
			}
			ts = append(ts, x+", expires "+time.UnixMilli(t.ExpiresAt).UTC().Format("2006-01-02")+")")
		}
		parts = append(parts, fmt.Sprintf("%d API tokens revoked: %s", len(ts), strings.Join(ts, "; ")))
	}
	if len(gone.Keys) > 0 {
		var ks []string
		for _, k := range gone.Keys {
			ks = append(ks, k.Name+" "+k.Fingerprint)
		}
		parts = append(parts, fmt.Sprintf("%d SSH keys removed: %s", len(ks), strings.Join(ks, "; ")))
	}
	if gone.Links > 0 {
		parts = append(parts, fmt.Sprintf("%d unused invite or reset links removed", gone.Links))
	}
	if len(gone.JoinTokens) > 0 {
		var js []string
		for _, j := range gone.JoinTokens {
			js = append(js, j.ID+" for pool "+j.Pool)
		}
		parts = append(parts, fmt.Sprintf("%d runner join tokens revoked: %s", len(js), strings.Join(js, "; ")))
	}
	if len(gone.Runners) > 0 {
		parts = append(parts, "runners they enrolled stay on, review: "+strings.Join(gone.Runners, ", "))
	}
	if len(gone.Agents) > 0 {
		parts = append(parts, fmt.Sprintf("%d agents they own switched off: %s", len(gone.Agents), strings.Join(gone.Agents, ", ")))
	}
	if made := s.mintedBy(r, name); len(made) > 0 {
		parts = append(parts, "review and rotate, made by them for service accounts or repositories and not ended with them: "+strings.Join(made, "; "))
	}
	if len(parts) > 0 {
		s.auditKept(r, who, "user.credentials_revoked", clip(name+" "+what+": "+strings.Join(parts, ". "), maxDetail))
	}
}

// mintedBy lists the tokens a person made for service accounts and repositories that are still there (the token's own
// record of who minted it), and, for tokens made before that was recorded, the entries of the audit trail that attribute
// one to them (such a token may be gone already).
func (s *Server) mintedBy(r *http.Request, name string) []string {
	var out []string
	listed := map[string]bool{}
	if toks, err := s.Engine.MintedBy(s.baseScope(r), name); err == nil {
		for _, t := range toks {
			listed[t.Name] = true
			out = append(out, t.Name+" (for "+t.User+", expires "+time.UnixMilli(t.ExpiresAt).UTC().Format("2006-01-02")+")")
		}
	}
	es, err := s.Engine.AuditLog(engine.AuditFilter{User: name, Action: "token.create", Limit: 500})
	if err != nil {
		return out
	}
	for _, e := range es {
		if e.Outcome == "ok" && !listed[e.Target] && mintedForOther(e.Detail) {
			out = append(out, e.Target+" ("+e.Detail+", "+time.UnixMilli(e.At).UTC().Format("2006-01-02")+", from the audit trail)")
		}
	}
	return out
}

// mintedForOther says whether the detail of a token.create entry is of a token made for someone else ("expires in 90
// days, for service:ci", possibly led by "via MCP; ", or a repository's "for owner/name").
func mintedForOther(detail string) bool {
	return strings.HasPrefix(detail, "for ") || strings.Contains(detail, ", for ") || strings.Contains(detail, "; for ")
}

// auditKept writes an audit entry and, should the database refuse it, tries again, and failing that logs the whole entry
// so that it is not lost.
func (s *Server) auditKept(r *http.Request, user, action, detail string) {
	e := engine.AuditEntry{At: s.Now().UnixMilli(), User: user, Source: s.clientAddr(r), RequestID: reqID(r), Action: action, Outcome: "ok", Detail: detail}
	var err error
	for try := 0; try < 4; try++ {
		if err = s.Engine.Audit(e); err == nil {
			return
		}
		time.Sleep(time.Duration(try+1) * 50 * time.Millisecond)
	}
	s.Log.Error("the audit entry could not be written; this is the record of it", "action", action, "user", user, "detail", detail, "err", err)
}
