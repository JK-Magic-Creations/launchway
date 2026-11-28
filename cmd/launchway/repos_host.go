package main

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"text/tabwriter"
)

const reposHostUsage = `Keeping code on another Git host (administrators; see the guide "Keep your code on another host"):
  launchway repos host list                                connections to outside Git hosts
  launchway repos host add NAME --kind KIND                connect a host of kind github, gitlab, gitea, forgejo, bitbucket, bitbucket-datacenter or plain (any Git server over https: base-url required, no webhook; the public service, or a self-managed
                         [--base-url URL] [--owner O]...   install with --base-url); --owner limits which owners or
                         [--credential-env NAME | --credential-file PATH]   groups Repositories may use
                         [--webhook-secret-env NAME | --webhook-secret-file PATH]
  launchway repos host matrix                              what each host kind can do (any signed-in user): native, emulated or none, with reasons
  launchway repos host remove NAME                         forget a connection no Repository uses
  launchway repos host test NAME                           who the credential is, token expiry, which permissions it has and lacks
  launchway repos host repositories NAME [--query TEXT]    the repositories the credential reaches
  launchway repos host webhooks NAME                      the webhooks Launchway made on the host: working, waiting, or why a repository is polled
  launchway repos outside webhook REPOSITORY [--rekey]        make a Repository's webhook again, or change its secret now
  launchway repos outside show REPOSITORY                     the outside repository of a Repository, and what its host cannot do
  launchway repos outside attach REPOSITORY [--connection NAME --repository OWNER/NAME]
                         [--statuses=false] [--comment=false]   attach a Repository, and switch its reports
  launchway repos outside detach REPOSITORY                   stop using the connection for a Repository
`

type outsideHostView struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	BaseURL       string   `json:"base_url"`
	Credential    string   `json:"credential"`
	WebhookSecret string   `json:"webhook_secret"`
	Owners        []string `json:"owners"`
}

func (cl *client) reposHost(args []string) error {
	if len(args) == 0 {
		return usageErr("launchway repos host list|matrix|add|remove|test|repositories|webhooks")
	}
	switch args[0] {
	case "list":
		var page struct {
			Items []outsideHostView `json:"items"`
		}
		if err := cl.call("GET", "/api/v1/outside-hosts", nil, &page); err != nil {
			return err
		}
		if len(page.Items) == 0 {
			fmt.Fprintln(cl.out, "No connections to outside Git hosts.")
		}
		tw := tabwriter.NewWriter(cl.out, 0, 4, 2, ' ', 0)
		for _, c := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.Name, c.Kind, c.BaseURL, c.Credential, strings.Join(c.Owners, ","))
		}
		return tw.Flush()
	case "matrix":
		return cl.reposHostMatrix()
	case "webhooks":
		if len(args) != 2 {
			return usageErr("launchway repos host webhooks NAME")
		}
		var page struct {
			Items []hookStatusView `json:"items"`
		}
		if err := cl.call("GET", "/api/v1/outside-hosts/"+url.PathEscape(args[1])+"/webhooks", nil, &page); err != nil {
			return err
		}
		if len(page.Items) == 0 {
			fmt.Fprintln(cl.out, "No webhooks have been made through this connection yet.")
		}
		for _, h := range page.Items {
			h.print(cl.out)
		}
		return nil
	case "remove":
		if len(args) != 2 {
			return usageErr("launchway repos host remove NAME")
		}
		if err := cl.call("DELETE", "/api/v1/outside-hosts/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "Removed %s.\n", args[1])
		return nil
	case "add":
		return cl.reposHostAdd(args[1:])
	case "test":
		if len(args) != 2 {
			return usageErr("launchway repos host test NAME")
		}
		var out struct {
			Report struct {
				Account      string  `json:"account"`
				TokenExpires *string `json:"token_expires"`
				Checks       []struct {
					Feature, Needs, Detail string
					OK                     bool
					NotChecked             bool `json:"not_checked"`
				} `json:"checks"`
			} `json:"report"`
		}
		if err := cl.call("POST", "/api/v1/outside-hosts/"+url.PathEscape(args[1])+"/test", map[string]any{}, &out); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "Signed in as %s.\n", out.Report.Account)
		if out.Report.TokenExpires != nil {
			fmt.Fprintf(cl.out, "The token expires %s.\n", *out.Report.TokenExpires)
		} else {
			fmt.Fprintln(cl.out, "The host does not say when the token expires.")
		}
		for _, c := range out.Report.Checks {
			switch {
			case c.OK && !c.NotChecked:
				fmt.Fprintf(cl.out, "  has   %s\n", c.Feature)
			case c.NotChecked:
				fmt.Fprintf(cl.out, "  not checked %s: needs %s. %s\n", c.Feature, c.Needs, c.Detail)
			default:
				fmt.Fprintf(cl.out, "  lacks %s: grant %s. %s\n", c.Feature, c.Needs, c.Detail)
			}
		}
		return nil
	case "repositories":
		fs := flag.NewFlagSet("repos host repositories", flag.ContinueOnError)
		q := fs.String("query", "", "only repositories whose path contains this text")
		pos, err := parseArgs(fs, args[1:])
		if err != nil || len(pos) != 1 {
			return usageErr("launchway repos host repositories NAME [--query TEXT]")
		}
		var page struct {
			Items []struct{ Path, DefaultBranch string } `json:"items"`
			Next  string                                 `json:"next"`
		}
		if err := cl.call("GET", "/api/v1/outside-hosts/"+url.PathEscape(pos[0])+"/repositories?q="+url.QueryEscape(*q), nil, &page); err != nil {
			return err
		}
		for _, r := range page.Items {
			fmt.Fprintln(cl.out, r.Path)
		}
		if page.Next != "" {
			fmt.Fprintf(cl.out, "More repositories follow (cursor %s).\n", page.Next)
		}
		return nil
	}
	return usageErr("unknown command repos host %s", args[0])
}

func (cl *client) reposHostAdd(args []string) error {
	fs := flag.NewFlagSet("repos host add", flag.ContinueOnError)
	kind := fs.String("kind", "", "github, gitlab, gitea, forgejo, bitbucket, bitbucket-datacenter (the self-managed Bitbucket product; its base-url is required) or plain (any Git server over https; base-url required)")
	base := fs.String("base-url", "", "a self-managed install's address; empty is the public service")
	cenv := fs.String("credential-env", "", "the NAME of an environment variable of the server that holds the token")
	cfile := fs.String("credential-file", "", "the path of a file on the server that holds the token")
	wenv := fs.String("webhook-secret-env", "", "the NAME of an environment variable that holds the webhook secret")
	wfile := fs.String("webhook-secret-file", "", "the path of a file that holds the webhook secret")
	var owners stringList
	fs.Var(&owners, "owner", "an owner or group Repositories may use (repeat)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || *kind == "" || (*cenv != "" && *cfile != "") || (*wenv != "" && *wfile != "") {
		return usageErr("launchway repos host add NAME --kind KIND [--base-url URL] [--owner O] [--credential-env NAME | --credential-file PATH] [--webhook-secret-env NAME | --webhook-secret-file PATH]")
	}
	body := map[string]any{"name": pos[0], "kind": *kind, "base_url": *base, "owners": []string(owners)}
	if *cenv != "" {
		body["credential"] = map[string]string{"env": *cenv}
	} else if *cfile != "" {
		body["credential"] = map[string]string{"file": *cfile}
	}
	if *wenv != "" {
		body["webhook_secret"] = map[string]string{"env": *wenv}
	} else if *wfile != "" {
		body["webhook_secret"] = map[string]string{"file": *wfile}
	}
	var out outsideHostView
	if err := cl.call("POST", "/api/v1/outside-hosts", body, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Connection %s added (%s %s). Run: launchway repos host test %s\n", out.Name, out.Kind, out.BaseURL, out.Name)
	return nil
}

func (cl *client) reposOutside(args []string) error {
	if len(args) < 2 {
		return usageErr("launchway repos outside show|attach|detach|webhook REPOSITORY")
	}
	path := "/api/v1/projects/" + url.PathEscape(args[1]) + "/outside"
	switch args[0] {
	case "show":
		var v struct {
			Connection, Repository string
			ReportStatuses         bool                         `json:"report_statuses"`
			ReportComment          bool                         `json:"report_comment"`
			Unsupported            map[string]map[string]string `json:"unsupported"`
			Webhook                *hookStatusView              `json:"webhook"`
		}
		if err := cl.call("GET", path, nil, &v); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s on %s. Commit statuses %v, pull request summary %v.\n", v.Repository, v.Connection, v.ReportStatuses, v.ReportComment)
		if v.Webhook != nil {
			v.Webhook.print(cl.out)
		}
		for k, d := range v.Unsupported {
			fmt.Fprintf(cl.out, "  this host cannot do %s: %s. %s\n", k, d["reason"], d["workaround"])
		}
		return nil
	case "webhook":
		fs := flag.NewFlagSet("repos outside webhook", flag.ContinueOnError)
		rekey := fs.Bool("rekey", false, "change the webhook's secret now")
		if _, err := parseArgs(fs, args[2:]); err != nil {
			return err
		}
		var st hookStatusView
		if err := cl.call("POST", path+"/webhook", map[string]any{"rekey": *rekey}, &st); err != nil {
			return err
		}
		st.print(cl.out)
		return nil
	case "detach":
		if err := cl.call("DELETE", path, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s no longer uses an outside connection.\n", args[1])
		return nil
	case "attach":
		fs := flag.NewFlagSet("repos outside attach", flag.ContinueOnError)
		conn := fs.String("connection", "", "the connection")
		repo := fs.String("repository", "", "OWNER/NAME on the host")
		st := fs.Bool("statuses", true, "write a commit status for each Flight")
		cm := fs.Bool("comment", true, "write one summary comment on pull requests")
		if _, err := parseArgs(fs, args[2:]); err != nil {
			return err
		}
		body := map[string]any{"connection": *conn, "repository": *repo, "report_statuses": *st, "report_comment": *cm}
		if err := cl.call("PUT", path, body, nil); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s is attached.\n", args[1])
		return nil
	}
	return usageErr("unknown command repos outside %s", args[0])
}

// reposHostMatrix prints, per host kind, the features that are not native, with the reason and what to do instead.
func (cl *client) reposHostMatrix() error {
	var m struct {
		Features []struct{ Key, Title string } `json:"features"`
		Kinds    []struct {
			Kind, Label  string
			Capabilities map[string]struct{ Support, Reason, Workaround string } `json:"capabilities"`
		} `json:"kinds"`
	}
	if err := cl.call("GET", "/api/v1/outside-host-matrix", nil, &m); err != nil {
		return err
	}
	for _, k := range m.Kinds {
		fmt.Fprintf(cl.out, "%s (%s)\n", k.Label, k.Kind)
		for _, f := range m.Features {
			if d := k.Capabilities[f.Key]; d.Support != "native" {
				fmt.Fprintf(cl.out, "  %-8s %s: %s Instead: %s\n", d.Support, f.Title, d.Reason, d.Workaround)
			}
		}
	}
	return nil
}

// hookStatusView is the status of a webhook Launchway made on an outside host.
type hookStatusView struct {
	State      string `json:"state"`
	Mode       string `json:"mode"`
	Reason     string `json:"reason"`
	Repository string `json:"repository"`
	VerifiedAt int64  `json:"verified_at"`
	RekeyedAt  int64  `json:"rekeyed_at"`
}

func (h hookStatusView) print(out io.Writer) {
	repo := h.Repository
	if repo == "" {
		repo = "the repository"
	}
	switch h.State {
	case "active":
		fmt.Fprintf(out, "Webhook on %s: working (first proved %s, secret changed %s).\n", repo, stamp(h.VerifiedAt), stamp(h.RekeyedAt))
	default:
		fmt.Fprintf(out, "Webhook on %s: %s; Launchway polls. %s\n", repo, h.State, h.Reason)
	}
}
