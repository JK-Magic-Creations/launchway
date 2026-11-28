package api

import (
	"context"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addInsightsTools registers the Insights tool: the same numbers as the Insights pages, for the Flights the caller may read.
func addInsightsTools(srv *mcp.Server, c *mcpCall) {
	addTool(srv, c, &mcp.Tool{Name: "get_insights", Annotations: readOnly("Get Insights"),
		Description: "How delivery is going over a period, for one Repository, one Project or every Repository you may see: Flight success rate and duration (median and 95th percentile) over time, time spent in the queue, the slowest and flakiest steps, test totals and failures, Launch frequency, lead time from merge to Launch, change failure rate and time to restore. Counts only Repositories you may read."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			Project string `json:"project,omitempty" jsonschema:"one Repository's name"`
			Unit    string `json:"unit,omitempty" jsonschema:"one Project's name"`
			View    string `json:"view,omitempty" jsonschema:"whose Repositories: team (My Projects) or all (default); mine counts as team"`
			From    string `json:"from,omitempty" jsonschema:"start of the period (default 30 days before the end)"`
			To      string `json:"to,omitempty" jsonschema:"end of the period (default now)"`
			Branch  string `json:"branch,omitempty" jsonschema:"count only runs of this branch"`
			Bucket  string `json:"bucket,omitempty" jsonschema:"hour, day, week or month (default chosen from the period)"`
		}) (map[string]any, error) {
			q := url.Values{"project": {in.Project}, "unit": {in.Unit}, "view": {in.View}, "from": {in.From}, "to": {in.To}, "branch": {in.Branch}, "bucket": {in.Bucket}}
			out := map[string]any{}
			err := c.apiJSON(ctx, "get_insights", http.MethodGet, "/api/v1/insights?"+q.Encode(), nil, &out)
			return out, err
		})
}
