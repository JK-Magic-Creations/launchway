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

// kindPlacer writes one key of a kind of step into a file.
type kindPlacer struct{ key, value string }

func (k kindPlacer) pairs(base [][2]string, indent string) string {
	return pairs(k.key, k.value, base, indent)
}

// item writes the keys as a list item at the indent of its dash.
func (k kindPlacer) item(base [][2]string, dash int) string {
	return spaces(dash) + "- " + k.pairs(base, spaces(dash+2))[dash+2:]
}

func plain(base [][2]string, indent string) string {
	var b strings.Builder
	for _, kv := range base {
		b.WriteString(indent + kv[0] + ": " + kv[1] + "\n")
	}
	return b.String()
}

func deployBase() [][2]string {
	return [][2]string{{"environment", "prod"}, {"argocd", "{ application: shop, write_back: { repo: gitops, branch: main, changes: " + changeOK + " } }"}, {"rollout", "{ name: shop, namespace: shop }"}}
}

const (
	deployNamed  = deployHead + "  deploy:\n    kind: deploy\n    needs: build\n"
	argocdHead   = deployNamed + "    environment: prod\n    argocd:\n      application: shop\n"
	writeBackOK  = "      write_back:\n        repo: gitops\n        branch: main\n        changes: [{ file: a.yaml, image: team/shop, tag: { run: short_sha } }]\n"
	imageTagsOK  = "    tags: [{ repository: team/app, tag: x }]\n"
	imageHead    = "pipeline: p\nsteps:\n  i:\n    kind: image\n"
	approvalHead = "pipeline: p\nsteps:\n  a:\n"
)

func placeKind(object, key, value string) string {
	if key == "needs" && value == "[]" && (object == "step_rollback" || object == "step_verify") {
		value = "[deploy]"
	}
	k := kindPlacer{key, value}
	for _, place := range []func(string) string{k.approval, k.image, k.delivery, k.verify} {
		if src := place(object); src != "" {
			return src
		}
	}
	return ""
}

func (k kindPlacer) approval(object string) string {
	switch object {
	case "step_approval":
		if k.key == "deployment" {
			return deployNamed + plain(deployBase(), "    ") + "  a:\n    kind: approval\n    needs: deploy\n    message: ok?\n" + k.pairs(nil, "    ")
		}
		return approvalHead + k.pairs([][2]string{{"kind", "approval"}, {"message", "ok?"}}, "    ")
	case "approvers":
		return approvalHead + "    kind: approval\n    message: ok?\n    approvers:\n" + k.pairs([][2]string{{"groups", "[owners]"}}, "      ")
	case "step_rollback":
		return deployNamed + plain(deployBase(), "    ") + "  r:\n" + k.pairs([][2]string{{"kind", "rollback"}, {"needs", "deploy"}, {"deployment", "deploy"}}, "    ")
	}
	return ""
}

func (k kindPlacer) image(object string) string {
	switch object {
	case "step_image":
		return "pipeline: p\nsteps:\n  i:\n" + k.pairs([][2]string{{"kind", "image"}, {"tags", "[{ repository: team/app, tag: x }]"}}, "    ")
	case "image_tag":
		return imageHead + "    tags:\n" + k.item([][2]string{{"repository", "team/app"}, {"tag", "x"}}, 6)
	case "image_cache":
		return imageHead + imageTagsOK + "    cache:\n" + k.pairs([][2]string{{"registry", "harbor"}, {"repository", "team/cache"}}, "      ")
	case "image_secret":
		return imageHead + imageTagsOK + "    secrets:\n" + k.item([][2]string{{"id", "npmrc"}, {"secret", "{ store: kube, key: k }"}}, 6)
	case "image_sign":
		return imageHead + imageTagsOK + "    sign:\n" + k.pairs([][2]string{{"key", "{ store: kube, key: cosign }"}}, "      ")
	case "image_scan":
		return imageHead + imageTagsOK + "    scan:\n" + k.pairs([][2]string{{"mode", "enforce"}, {"fail_on", "high"}}, "      ")
	}
	return ""
}

func (k kindPlacer) delivery(object string) string {
	synced := argocdHead + writeBackOK
	switch object {
	case "step_deploy":
		return deployHead + "  deploy:\n" + k.pairs(append([][2]string{{"kind", "deploy"}, {"needs", "build"}}, deployBase()...), "    ")
	case "argocd":
		return deployNamed + "    environment: prod\n    argocd:\n" + k.pairs([][2]string{{"application", "shop"}, {"write_back", "{ repo: gitops, branch: main, changes: " + changeOK + " }"}}, "      ")
	case "write_back":
		return argocdHead + "      write_back:\n" + k.pairs([][2]string{{"repo", "gitops"}, {"branch", "main"}, {"changes", changeOK}}, "        ")
	case "change":
		base := [][2]string{{"file", "a.yaml"}, {"image", "team/shop"}, {"tag", "{ run: short_sha }"}}
		if k.key == "set" || k.key == "value" {
			base = [][2]string{{"file", "a.yaml"}, {"set", "image.tag"}, {"value", "{ run: short_sha }"}}
		}
		return argocdHead + "      write_back:\n        repo: gitops\n        branch: main\n        changes:\n" + k.item(base, 10)
	case "sync":
		return synced + "      sync:\n" + k.pairs([][2]string{{"request", "auto"}}, "        ")
	case "sync_resource":
		return synced + "      sync:\n        resources:\n" + k.item([][2]string{{"kind", "Deployment"}, {"name", "shop"}}, 10)
	case "rollout_ref":
		return synced + "    rollout:\n" + k.pairs([][2]string{{"name", "shop"}, {"namespace", "shop"}}, "      ")
	}
	return ""
}

func (k kindPlacer) verify(object string) string {
	deploy := deployNamed + plain(deployBase(), "    ")
	head := deploy + "  v:\n    kind: verify\n    needs: deploy\n    deployment: deploy\n"
	metrics := head + "    metrics:\n"
	const metric = "      - name: errors\n        source: prometheus\n"
	switch object {
	case "step_verify":
		up := [2]string{"metrics", "[{ name: errors, source: prometheus, query: up }]"}
		if k.key == "environment" || k.key == "service" {
			return deploy + "  v:\n" + k.pairs([][2]string{{"kind", "verify"}, {"needs", "deploy"}, up, {"environment", "prod"}, {"service", "shop"}}, "    ")
		}
		return deploy + "  v:\n" + k.pairs([][2]string{{"kind", "verify"}, {"needs", "deploy"}, {"deployment", "deploy"}, up}, "    ")
	case "verify_metric":
		base := [][2]string{{"name", "errors"}, {"source", "prometheus"}}
		if k.key != "statement" && k.key != "check" {
			base = append(base, [2]string{"query", "up"})
		}
		return metrics + k.item(base, 6)
	case "verify_fail_fast":
		return metrics + metric + "        query: up\n        fail_fast:\n" + k.pairs(nil, "          ")
	case "verify_check":
		url := "http://api.shop:8080/health"
		if k.key == "kind" {
			url = "api.shop:8080"
		}
		return metrics + metric + "        check:\n" + k.pairs([][2]string{{"url", "\"" + url + "\""}}, "          ")
	case "verify_check_json":
		return metrics + metric + "        check:\n          url: \"http://api.shop:8080/health\"\n          json:\n" +
			k.pairs([][2]string{{"path", "status"}, {"equals", "ok"}}, "            ")
	case "verify_log":
		base := [][2]string{{"name", "app"}, {"source", "loki"}, {"query", "'{app=\"x\"}'"}}
		if k.key == "statement" {
			base = base[:2]
		}
		return head + "    logs:\n" + k.item(base, 6)
	}
	return ""
}
