package main

import (
	"flag"
	"fmt"
	"net/url"
	"strconv"
	"text/tabwriter"
)

// reposSummary prints the Repositories list the web page shows: one answer with each Repository's Project, its last
// Flight on the default branch, its open pull requests and where it lives.
func (cl *client) reposSummary(args []string) error {
	fs := flag.NewFlagSet("repos summary", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print as JSON")
	limit := fs.Int("limit", 0, "rows per page (at most 500)")
	cursor := fs.String("cursor", "", "the next value of an earlier answer")
	all := fs.Bool("all", false, "follow every page")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var out struct {
		Items []struct {
			Name      string `json:"name"`
			Path      string `json:"path"`
			CMDBID    string `json:"cmdb_id"`
			Host      string `json:"host"`
			Project   string `json:"project"`
			Language  string `json:"language"`
			OpenPulls int    `json:"open_pulls"`
			Last      *struct {
				Number int    `json:"number"`
				Status string `json:"status"`
			} `json:"last"`
		} `json:"items"`
		Next string `json:"next"`
	}
	for at := *cursor; ; {
		q := url.Values{}
		if *limit > 0 {
			q.Set("limit", strconv.Itoa(*limit))
		}
		if at != "" {
			q.Set("cursor", at)
		}
		var page = out
		page.Items = nil
		if err := cl.call("GET", "/api/v1/repository-list?"+q.Encode(), nil, &page); err != nil {
			return err
		}
		out.Items = append(out.Items, page.Items...)
		out.Next = page.Next
		if !*all || page.Next == "" {
			break
		}
		at = page.Next
	}
	return cl.print(out, *asJSON, func() {
		if len(out.Items) == 0 {
			fmt.Fprintln(cl.out, "No Repositories yet.")
			return
		}
		tw := tabwriter.NewWriter(cl.out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "REPOSITORY\tPROJECT\tHOST\tCMDB\tLAST FLIGHT\tOPEN PULLS")
		for _, r := range out.Items {
			name := r.Name
			if name == "" {
				name = r.Path
			}
			last := "none"
			if r.Last != nil {
				last = fmt.Sprintf("#%d %s", r.Last.Number, r.Last.Status)
			}
			proj := r.Project
			if proj == "" {
				proj = "unassigned"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\n", name, proj, r.Host, r.CMDBID, last, r.OpenPulls)
		}
		_ = tw.Flush()
		if out.Next != "" {
			fmt.Fprintf(cl.out, "More: --all, or --cursor %q\n", out.Next)
		}
	})
}
