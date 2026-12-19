package definition

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// The kinds of step: a script (the default), an approval, an image build, a delivery, a verification and a
// rollback. A kind decides which keys a step takes (PIPE-20). The body of every kind but the script is read by
// the readers of body.go.

// Kind values of Step.Kind. A script step has no kind in the normalized definition.
const (
	KindApproval = "approval"
	KindImage    = "image"
	KindDeploy   = "deploy"
	KindVerify   = "verify"
	KindRollback = "rollback"
)

var (
	kindNames = []string{"step", KindApproval, KindImage, KindDeploy, KindVerify, KindRollback}

	envNameBody    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	kubeNameRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
	repoNameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	registryNameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	imageRepoRe    = regexp.MustCompile(`^[a-z0-9]+([._/-][a-z0-9]+)*$`)
	buildNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	buildArgRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	secretIDRe     = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
	platformRe     = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+(/[a-z0-9]+)?$`)
	userNameRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._:/-]{0,127}$`)
	verifyNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	paramNameRe    = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,62}$`)
	yamlPathRe     = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,200}$`)
	indexRe        = regexp.MustCompile(`^[A-Za-z0-9*][A-Za-z0-9._*,-]{0,254}$`)
	refNameRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)
)

// commonKeys picks keys that every kind shares from the script step's table, and the kind key.
func commonKeys(kind string, names ...string) []keySpec {
	all := append(supportedStepKeys(), stepLaterlessExtras()...)
	var out []keySpec
	for _, n := range names {
		for _, k := range all {
			if k.name == n {
				out = append(out, k)
				break
			}
		}
	}
	return append(out, kindKey(kind))
}

func kindKey(kind string) keySpec {
	return keySpec{name: "kind", doc: "What the step is: step (the default, runs commands), approval, image, deploy, verify or rollback.",
		shape: func(Limits) map[string]any { return map[string]any{"const": kind} }, example: kind, def: "step"}
}

// stepLaterlessExtras are the keys of the script step that other kinds share and that are defined outside
// supportedStepKeys.
func stepLaterlessExtras() []keySpec {
	var out []keySpec
	for _, k := range stepObject().keys {
		if k.later == "" && (k.name == "retry" || k.name == "on_failure") {
			out = append(out, k)
		}
	}
	return out
}

func kindObject(id, title, kind string, common []string, body []keySpec, refused ...[]keySpec) object {
	keys := append(commonKeys(kind, common...), body...)
	return object{id: id, title: title, keys: withLater(keys, refused...)}
}

func approvalObject() object {
	return kindObject("step_approval", "an approval step", KindApproval, []string{"description", "needs", "when", "timeout"}, []keySpec{
		field("message", "The question to decide: one line of at most 500 characters.", rText(nil, 500, "a message"), textShape(500, ""), "Deploy this build to prod?", required()),
		field("approvers", "Who may decide and how many distinct people must approve. Default: anyone with the operator role, one approval.", rObject(approversObject), refShape("approvers"), "{ groups: [owners] }"),
		field("deployment", "A deploy step this approval guards. The approval must need it.", rText(stepNameRe, 63, "a step name"), textShape(63, stepNamePattern), "deploy"),
	}, later("asking for typed answers is not supported yet", "inputs"))
}

func refShape(id string) func(Limits) map[string]any { return ref(id) }

func approversObject() object {
	names := rList(rText(userNameRe, 128, "a name"), 1, 50, true, true)
	nameShape := listShape(func(Limits) map[string]any { return stringShape(`^[A-Za-z0-9][A-Za-z0-9@._:/-]{0,127}$`, 128) }, 1, 50, true)
	return object{id: "approvers", title: "approvers", keys: []keySpec{
		field("groups", "Groups, as the sign-in provider gives them. A member of any may decide.", names, nameShape, "[owners]"),
		field("users", "Users. Any of them may decide.", names, nameShape, "[alice]"),
		field("count", "How many distinct people must approve, 1 to 5. With users only, not more than the users listed.", rWhole(1, 5), wholeShapeFn(1, 5), "2", defaultsTo(1)),
	}}
}

func rollbackObject() object {
	return kindObject("step_rollback", "a rollback step", KindRollback, []string{"description", "needs", "timeout"}, []keySpec{
		field("deployment", "The deploy step it rolls back. The step must need it.", rText(stepNameRe, 63, "a step name"), textShape(63, stepNamePattern), "deploy", required()),
		field("abort_first", "Abort the deployment's rollout first, then revert. Needs a rollout on the deploy step.", rBool, boolShape, "true", defaultsTo(false)),
	})
}

func imageBuildObject() object {
	return kindObject("step_image", "an image step", KindImage, []string{"description", "needs", "when", "timeout", "retry", "on_failure"}, []keySpec{
		field("context", "The build context: a directory of the workspace. Default: the workspace.", rWorkPath, textShape(256, ""), "docker", defaultsTo(".")),
		field("file", "The Dockerfile, relative to the workspace. Default: Dockerfile in the context.", rWorkPath, textShape(256, ""), "docker/Dockerfile"),
		field("target", "A stage of the Dockerfile.", rText(buildNameRe, 128, "a stage name"), textShape(128, buildNameRe.String()), "release"),
		field("platforms", "os/arch or os/arch/variant, one value or a list: at most 8, no repeats. Default: the builder's own.",
			rList(rText(platformRe, 40, "a platform such as linux/amd64"), 1, 8, true, true), listShape(func(Limits) map[string]any { return stringShape(platformRe.String(), 40) }, 1, 8, true), "[linux/amd64, linux/arm64]"),
		field("build_args", "Build arguments, name to a value. At most 50. Recorded in the provenance: never put a secret in one.",
			rMap(buildArgRe, 50, rValue("output", "run", "input")), mapShape(buildArgRe.String(), 50, valueShape), "{ GIT_SHA: { run: sha } }"),
		field("secrets", "Build secrets, each { id, secret }. At most 20. They reach the build only as RUN --mount=type=secret.",
			rList(rObject(imageSecretObject), 1, 20, false, false), listShape(refShape("image_secret"), 1, 20, false), "[{ id: npmrc, secret: { store: kube, key: npmrc } }]"),
		field("tags", "Names to push under: { registry, repository, tag }. At least 1, at most 20; required unless push is false.",
			rList(rObject(imageTagObject), 1, 20, false, false), listShape(refShape("image_tag"), 1, 20, false), "[{ repository: team/app, tag: { run: short_sha } }]"),
		field("push", "Push the image. Pull-request and draft runs never push, whatever it says. Default true.", rBool, boolShape, "false", defaultsTo(true)),
		field("cache", "A repository the build cache is read from and written to: { registry, repository }.", rObject(imageCacheObject), refShape("image_cache"), "{ registry: harbor, repository: team/cache }"),
		field("sbom", "Make a CycloneDX SBOM of each platform's image. Default false.", rBool, boolShape, "true", defaultsTo(false)),
		field("provenance", "Record where the image came from. Default true.", rBool, boolShape, "false", defaultsTo(true)),
		field("sign", "true signs with the Station's own key; a mapping signs with a key from a secret store.", rBoolOr(rObject(imageSignObject)),
			func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{boolShape(l), ref("image_sign")(l)}}
			}, "true"),
		field("scan", "true scans for known vulnerabilities and records them; a mapping sets the policy { mode, fail_on }.", rBoolOr(rObject(imageScanObject)),
			func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{boolShape(l), ref("image_scan")(l)}}
			}, "{ mode: enforce, fail_on: high }"),
	}, later("fetching artifacts of earlier steps into the build is not supported yet", "fetch"))
}

var workPathRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,255}$`)

// rWorkPath reads a path inside the workspace.
func rWorkPath(p *parser, n *yaml.Node, at string) (any, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return nil, false
	}
	if !workPathRe.MatchString(text) || text == ".." || strings.HasPrefix(text, "../") || strings.Contains(text, "/../") || strings.HasSuffix(text, "/..") {
		p.fail(n, at, CodeValue, "this must be a path inside the workspace, without .. or a leading /", "")
		return nil, false
	}
	return text, true
}

func imageTagObject() object {
	return object{id: "image_tag", title: "an image tag", keys: []keySpec{
		field("registry", "A registry the Station's configuration names, in lower case. Default: the built-in registry.", rText(registryNameRe, 63, "a registry name"), textShape(63, registryNameRe.String()), "harbor"),
		field("repository", "The repository in that registry, without the host, such as team/app.", rText(imageRepoRe, 255, "a repository name"), textShape(255, imageRepoRe.String()), "team/app", required()),
		field("tag", "The tag: text, or { run: short_sha } or { output: step.key }.", rValue("output", "run", "input"), valueShape, "{ run: short_sha }", required()),
	}}
}

func imageCacheObject() object {
	return object{id: "image_cache", title: "an image cache", keys: []keySpec{
		field("registry", "A registry the Station's configuration names.", rText(registryNameRe, 63, "a registry name"), textShape(63, registryNameRe.String()), "harbor", required()),
		field("repository", "The cache repository, such as team/cache/app.", rText(imageRepoRe, 255, "a repository name"), textShape(255, imageRepoRe.String()), "team/cache", required()),
	}}
}

func imageSecretObject() object {
	return object{id: "image_secret", title: "an image build secret", keys: []keySpec{
		field("id", "The ID the Dockerfile uses in RUN --mount=type=secret,id=. Unique in the step.", rText(secretIDRe, 64, "a secret id"), textShape(64, secretIDRe.String()), "npmrc", required()),
		field("secret", "Where the value is kept: a secret reference.", rSecretRef, secretRefShape, "{ store: kube, key: npmrc }", required()),
	}}
}

func imageSignObject() object {
	return object{id: "image_sign", title: "image signing", keys: []keySpec{
		field("key", "A cosign private key in a secret store: a secret reference.", rSecretRef, secretRefShape, "{ store: kube, key: cosign }", required()),
		field("password", "The key's password, if it is encrypted: a secret reference.", rSecretRef, secretRefShape, "{ store: kube, key: cosign-password }"),
	}}
}

func imageScanObject() object {
	return object{id: "image_scan", title: "image scanning", keys: []keySpec{
		field("mode", "report records what is found; enforce fails the step, before anything is pushed, on a finding at fail_on or worse. Default report.",
			rEnum("report", "enforce"), enumShape("report", "enforce"), "enforce", defaultsTo("report")),
		field("fail_on", "critical, high, medium or low. Required with mode: enforce.", rEnum("critical", "high", "medium", "low"), enumShape("critical", "high", "medium", "low"), "high"),
	}}
}
