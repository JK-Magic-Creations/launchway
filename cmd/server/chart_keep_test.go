package main

import "testing"

// Every volume the chart makes as a claim of its own holds data: objects, backup sets or the bundles of repositories. helm uninstall
// keeps each. (The claims of a StatefulSet are not release resources, and Helm leaves them.)
func TestChartUninstallKeepsEveryVolume(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		var problems []string
		for _, o := range r.of("PersistentVolumeClaim") {
			seen++
			if o.Metadata.Annotations["helm.sh/resource-policy"] != "keep" {
				problems = append(problems, o.label()+" is removed by helm uninstall")
			}
		}
		return problems
	})
	if seen == 0 {
		t.Fatal("no render makes a volume claim, so nothing was checked")
	}
}
