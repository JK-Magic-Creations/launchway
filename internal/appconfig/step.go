package appconfig

import (
	"fmt"
	"strings"
)

// StepInput is what a step template is written for.
type StepInput struct {
	Project, Service, Environment, Zone string
	Format, Path                        string
}

// StepTemplate writes the commands that give a machine or a function its
// settings, for a pipeline step to run: it fetches the rendered file with the
// command line and puts it in place. runtime is vm, bootc or serverless (or
// empty for a machine).
func StepTemplate(runtime string, in StepInput) string {
	zone := ""
	if in.Zone != "" {
		zone = " --zone " + in.Zone
	}
	get := fmt.Sprintf("launchway config app render %s %s --env %s%s --format %s", in.Project, in.Service, in.Environment, zone, in.Format)
	path := in.Path
	if path == "" {
		path = "/etc/" + in.Service + "/settings." + map[string]string{FormatEnv: "env", FormatJSON: "json", FormatYAML: "yaml", FormatProperties: "properties"}[in.Format]
	}
	var b strings.Builder
	b.WriteString("# Gives " + in.Service + " in " + in.Environment + " its static settings. Adapt the reload to your service.\n")
	switch runtime {
	case "serverless":
		b.WriteString("# Environment variables of a function are set from the env format; the provider's own command sets them.\n")
		fmt.Fprintf(&b, "%s --format env > settings.env\n", strings.Replace(get, " --format "+in.Format, "", 1))
		b.WriteString("# for example, with the provider's command line:  <provider-cli> set-environment <function> --from-file settings.env\n")
	default:
		fmt.Fprintf(&b, "set -eu\n%s > %s.new\n", get, path)
		fmt.Fprintf(&b, "install -m 0640 %s.new %s && rm %s.new\n", path, path, path)
		fmt.Fprintf(&b, "systemctl reload %s || systemctl restart %s\n", in.Service, in.Service)
	}
	return b.String()
}
