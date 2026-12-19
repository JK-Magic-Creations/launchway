package definition

import "strings"

// The files that hold one key of a kind of step, with the keys its neighbours need beside it, so that the tests of
// the key tables can try one key at a time.

const deployHead = `pipeline: p
steps:
  build:
    image: ` + okImage + `
    run: x
`

var changeOK = "[{ file: a.yaml, image: team/shop, tag: { run: short_sha } }]"

func spaces(n int) string { return strings.Repeat(" ", n) }

// item writes pairs as a list item at the indent of its dash.
func item(pairs func([][2]string, string) string, base [][2]string, dash int) string {
	return spaces(dash) + "- " + pairs(base, spaces(dash+2))[dash+2:]
}

func placeKind(object, key, value string) string {
	if key == "needs" && value == "[]" && (object == "step_rollback" || object == "step_verify") {
		value = "[deploy]"
	}
	pairs := func(base [][2]string, indent string) string {
		var b strings.Builder
		done := false
		for _, kv := range base {
			if kv[0] == key {
				kv[1], done = value, true
			}
			b.WriteString(indent + kv[0] + ": " + kv[1] + "\n")
		}
		if !done {
			b.WriteString(indent + key + ": " + value + "\n")
		}
		return b.String()
	}
	plain := func(base [][2]string, indent string) string {
		var b strings.Builder
		for _, kv := range base {
			b.WriteString(indent + kv[0] + ": " + kv[1] + "\n")
		}
		return b.String()
	}
	deployBase := [][2]string{{"environment", "prod"}, {"argocd", "{ application: shop, write_back: { repo: gitops, branch: main, changes: " + changeOK + " } }"}, {"rollout", "{ name: shop, namespace: shop }"}}
	deploy := deployHead + "  deploy:\n    kind: deploy\n    needs: build\n"
	writeBack := "      write_back:\n        repo: gitops\n        branch: main\n        changes: " + changeOK + "\n"
	tagsOK := "    tags: [{ repository: team/app, tag: x }]\n"
	image := func(prefix string) string { return "pipeline: p\nsteps:\n  i:\n    kind: image\n" + prefix }
	verifyHead := deploy + plain(deployBase, "    ") + "  v:\n    kind: verify\n    needs: deploy\n    deployment: deploy\n"
	metricsHead := func(rest string) string { return verifyHead + "    metrics:\n" + rest }
	metricBase := func() [][2]string {
		if key == "statement" || key == "check" {
			return [][2]string{{"name", "errors"}, {"source", "prometheus"}}
		}
		return [][2]string{{"name", "errors"}, {"source", "prometheus"}, {"query", "up"}}
	}
	switch object {
	case "step_approval":
		if key == "deployment" {
			return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n" + plain(deployBase, "    ") + "  a:\n    kind: approval\n    needs: deploy\n    message: ok?\n" + pairs(nil, "    ")
		}
		return "pipeline: p\nsteps:\n  a:\n" + pairs([][2]string{{"kind", "approval"}, {"message", "ok?"}}, "    ")
	case "approvers":
		return "pipeline: p\nsteps:\n  a:\n    kind: approval\n    message: ok?\n    approvers:\n" + pairs([][2]string{{"groups", "[owners]"}}, "      ")
	case "step_rollback":
		return deploy + plain(deployBase, "    ") + "  r:\n" + pairs([][2]string{{"kind", "rollback"}, {"needs", "deploy"}, {"deployment", "deploy"}}, "    ")
	case "step_image":
		return "pipeline: p\nsteps:\n  i:\n" + pairs([][2]string{{"kind", "image"}, {"tags", "[{ repository: team/app, tag: x }]"}}, "    ")
	case "image_tag":
		return image("    tags:\n" + item(pairs, [][2]string{{"repository", "team/app"}, {"tag", "x"}}, 6))
	case "image_cache":
		return image(tagsOK + "    cache:\n" + pairs([][2]string{{"registry", "harbor"}, {"repository", "team/cache"}}, "      "))
	case "image_secret":
		return image(tagsOK + "    secrets:\n" + item(pairs, [][2]string{{"id", "npmrc"}, {"secret", "{ store: kube, key: k }"}}, 6))
	case "image_sign":
		return image(tagsOK + "    sign:\n" + pairs([][2]string{{"key", "{ store: kube, key: cosign }"}}, "      "))
	case "image_scan":
		return image(tagsOK + "    scan:\n" + pairs([][2]string{{"mode", "enforce"}, {"fail_on", "high"}}, "      "))
	case "step_deploy":
		return deployHead + "  deploy:\n" + pairs(append([][2]string{{"kind", "deploy"}, {"needs", "build"}}, deployBase...), "    ")
	case "argocd":
		return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n" + pairs([][2]string{{"application", "shop"}, {"write_back", "{ repo: gitops, branch: main, changes: " + changeOK + " }"}}, "      ")
	case "write_back":
		return deployHead +
			"  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n      application: shop\n      write_back:\n" + pairs([][2]string{{"repo", "gitops"}, {"branch", "main"}, {"changes", changeOK}}, "        ")
	case "change":
		base := [][2]string{{"file", "a.yaml"}, {"image", "team/shop"}, {"tag", "{ run: short_sha }"}}
		if key == "set" || key == "value" {
			base = [][2]string{{"file", "a.yaml"}, {"set", "image.tag"}, {"value", "{ run: short_sha }"}}
		}
		return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n      application: shop\n      write_back:\n        repo: gitops\n        branch: main\n        changes:\n" +
			item(pairs, base, 10)
	case "sync":
		return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n      application: shop\n" + writeBack + "      sync:\n" + pairs([][2]string{{"request", "auto"}}, "        ")
	case "sync_resource":
		return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n      application: shop\n" + writeBack + "      sync:\n        resources:\n" +
			item(pairs, [][2]string{{"kind", "Deployment"}, {"name", "shop"}}, 10)
	case "rollout_ref":
		return deployHead + "  deploy:\n    kind: deploy\n    needs: build\n    environment: prod\n    argocd:\n      application: shop\n" + writeBack + "    rollout:\n" +
			pairs([][2]string{{"name", "shop"}, {"namespace", "shop"}}, "      ")
	case "step_verify":
		if key == "environment" || key == "service" {
			return deploy + plain(deployBase, "    ") + "  v:\n" + pairs([][2]string{{"kind", "verify"}, {"needs", "deploy"}, {"metrics", "[{ name: errors, source: prometheus, query: up }]"}, {"environment", "prod"}, {"service", "shop"}}, "    ")
		}
		return deploy + plain(deployBase, "    ") + "  v:\n" +
			pairs([][2]string{{"kind", "verify"}, {"needs", "deploy"}, {"deployment", "deploy"}, {"metrics", "[{ name: errors, source: prometheus, query: up }]"}}, "    ")
	case "verify_metric":
		return metricsHead(item(pairs, metricBase(), 6))
	case "verify_fail_fast":
		return metricsHead("      - name: errors\n        source: prometheus\n        query: up\n        fail_fast:\n" + pairs(nil, "          "))
	case "verify_check":
		url := "http://api.shop:8080/health"
		if key == "kind" {
			url = "api.shop:8080"
		}
		return metricsHead("      - name: errors\n        source: prometheus\n        check:\n" + pairs([][2]string{{"url", "\"" + url + "\""}}, "          "))
	case "verify_check_json":
		return metricsHead("      - name: errors\n        source: prometheus\n        check:\n          url: \"http://api.shop:8080/health\"\n          json:\n" +
			pairs([][2]string{{"path", "status"}, {"equals", "ok"}}, "            "))
	case "verify_log":
		base := [][2]string{{"name", "app"}, {"source", "loki"}, {"query", "'{app=\"x\"}'"}}
		if key == "statement" {
			base = [][2]string{{"name", "app"}, {"source", "loki"}}
		}
		return verifyHead + "    logs:\n" + item(pairs, base, 6)
	}
	return ""
}

func kindKeyPath(object, key string) string {
	switch object {
	case "step_approval":
		return "steps.a." + key
	case "approvers":
		return "steps.a.approvers." + key
	case "step_rollback":
		return "steps.r." + key
	case "step_image":
		return "steps.i." + key
	case "image_tag":
		return "steps.i.tags[0]." + key
	case "image_cache":
		return "steps.i.cache." + key
	case "image_secret":
		return "steps.i.secrets[0]." + key
	case "image_sign":
		return "steps.i.sign." + key
	case "image_scan":
		return "steps.i.scan." + key
	case "step_deploy":
		return "steps.deploy." + key
	case "argocd":
		return "steps.deploy.argocd." + key
	case "write_back":
		return "steps.deploy.argocd.write_back." + key
	case "change":
		return "steps.deploy.argocd.write_back.changes[0]." + key
	case "sync":
		return "steps.deploy.argocd.sync." + key
	case "sync_resource":
		return "steps.deploy.argocd.sync.resources[0]." + key
	case "rollout_ref":
		return "steps.deploy.rollout." + key
	case "step_verify":
		return "steps.v." + key
	case "verify_metric":
		return "steps.v.metrics[0]." + key
	case "verify_fail_fast":
		return "steps.v.metrics[0].fail_fast." + key
	case "verify_check":
		return "steps.v.metrics[0].check." + key
	case "verify_check_json":
		return "steps.v.metrics[0].check.json." + key
	case "verify_log":
		return "steps.v.logs[0]." + key
	}
	return key
}
