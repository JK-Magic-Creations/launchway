# One definition of every gate. `make check` runs them all, in this order; the pipeline
# (.launchway/pipeline.yaml) calls the same targets, and a test in tools/archtest fails when
# the two lists differ. Nothing here may ignore a failure.

# No target may ask a person for a username, password or passphrase.
unexport SSH_ASKPASS
export GIT_ASKPASS := /bin/false
export GIT_TERMINAL_PROMPT := 0
export SSH_ASKPASS_REQUIRE := never

SHELL := /bin/sh

# Every go command, tool builds and go-licenses included, runs with the exact toolchain go.mod names (scripts/ci/toolchain.sh).
export GOTOOLCHAIN := $(or $(shell sh scripts/ci/toolchain.sh print),$(error no exact Go toolchain: see the message above))
.DEFAULT_GOAL := help

# The gates, in the order `make check` runs them: the quick ones first, then the tests.
# One explicit limit for every `go test` of a gate: a hang still fails, but not at a ten-minute default that a loaded machine can reach.
GO_TEST_TIMEOUT := 30m
# The web-* gates check the web application under web/; each one is a program in web/gates.
GATES := fmt vet tidy generated arch lint lint-shell docs vulncheck licenses secrets web-format web-lint web-types web-unused web-design web-test web-build web-dependencies web-audit test
# The gates that need a browser. They are not in GATES, which the judge runs in an image without one; the pipeline runs each in a
# blocking step of its own, in the pinned browser image, and the test step waits for it (tools/archtest pins both). Locally,
# `make check-browser` runs them where a browser is present.
BROWSER_GATES := web-e2e
# The gates that run once a day on main, not on every change (they take minutes, and the judge already runs on every change; the
# test of a real object store needs a service the daily run is given).
DAILY_GATES := judge-e2e real-store judge-go-e2e

# Pinned tools. A version is an exact release; go install checks the module download against
# the Go checksum database. shellcheck is a pinned download with a pinned SHA-256
# (scripts/security/install-shellcheck.sh).
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION := v1.10.0
GO_LICENSES_VERSION := v2.0.1
GITLEAKS_VERSION := v8.30.1
GOIMPORTS_VERSION := v0.54.0
MISSPELL_VERSION := v0.8.0
SHELLCHECK_VERSION := v0.11.0
SQLC_VERSION := v1.31.1
CRANE_VERSION := v0.22.1

# The tests that need PostgreSQL run against a throwaway server. In the pipeline it is the step's service (the address comes from
# scripts/ci/go-env.sh); on a laptop scripts/ci/test-postgres.sh starts one with Podman. A test that needs the server fails
# when it is missing.
PG = LAUNCHWAY_TEST_POSTGRES="$$(sh scripts/ci/test-postgres.sh ensure)"

TOOLS := $(CURDIR)/bin/tools
TOOLBIN := $(TOOLS)/bin
STAMPS := $(TOOLS)/stamps
export PATH := $(TOOLBIN):$(PATH)

TOOL_STAMPS := $(STAMPS)/golangci-lint-$(GOLANGCI_LINT_VERSION)-$(GOTOOLCHAIN) $(STAMPS)/govulncheck-$(GOVULNCHECK_VERSION)-$(GOTOOLCHAIN) \
	$(STAMPS)/go-licenses-$(GO_LICENSES_VERSION)-$(GOTOOLCHAIN) $(STAMPS)/gitleaks-$(GITLEAKS_VERSION)-$(GOTOOLCHAIN) \
	$(STAMPS)/goimports-$(GOIMPORTS_VERSION)-$(GOTOOLCHAIN) $(STAMPS)/misspell-$(MISSPELL_VERSION)-$(GOTOOLCHAIN) \
	$(STAMPS)/shellcheck-$(SHELLCHECK_VERSION) $(STAMPS)/sqlc-$(SQLC_VERSION)-$(GOTOOLCHAIN)

# The gate tools of this repository (tools/doccheck, tools/covercheck, tools/lintfilter, tools/protect, tools/walltable, tools/inventory) are built once, with the pinned
# tools, into bin/tools/bin, and a gate runs that binary: no gate tool is compiled from a build cache that the tests
# of the same run could have written. The stamp is keyed by the content of tools/ and by the toolchain, so it is rebuilt when either changes
# (a tool built by another Go finds that Go's library, which go-licenses needs, in a place that is not this toolchain's).
GATE_TOOLS := doccheck covercheck lintfilter protect walltable inventory shardtest
GATE_KEY := $(shell find tools -type f | LC_ALL=C sort | xargs sha256sum | sha256sum | cut -c1-16)
GATE_STAMP := $(STAMPS)/gate-tools-$(GATE_KEY)-$(GOTOOLCHAIN)
# The programs have one path whatever the key, so the stamps of other keys go before a build: one left behind would say that
# a program built from other content is this one.
$(GATE_STAMP):
	@mkdir -p $(STAMPS) $(TOOLBIN)
	@rm -f $(STAMPS)/gate-tools-*
	$(foreach t,$(GATE_TOOLS),GOWORK=off go build -o $(TOOLBIN)/$(t) ./tools/$(t) &&) true
	@touch $@

.PHONY: openbao-test test-runtime test-kubernetes help check check-browser prepush daily judge judge-go tools web-tools toolchain warm gates generate data-inventory kernel-ci-image server-image station-image edge-image fuzz timing bench-jobs bench-api fuzz-crypt fuzz-webauthn chart-check backup-test $(GATES) $(BROWSER_GATES) $(DAILY_GATES)

# The image the pipeline's steps run in: the pinned Go image, the pinned gate tools and the pinned packages. Scan it, push it to the
# installation's own registry. The pipeline does not use this image yet.
IMAGE ?= localhost/kernel-ci:$(GOTOOLCHAIN)
kernel-ci-image:
	podman build -f deploy/images/kernel-ci/Containerfile -t $(IMAGE) \
		--build-arg GO_TOOLCHAIN=$(GOTOOLCHAIN) --build-arg GOLANGCI_LINT_VERSION=$(GOLANGCI_LINT_VERSION) \
		--build-arg GOVULNCHECK_VERSION=$(GOVULNCHECK_VERSION) --build-arg GO_LICENSES_VERSION=$(GO_LICENSES_VERSION) \
		--build-arg GITLEAKS_VERSION=$(GITLEAKS_VERSION) --build-arg GOIMPORTS_VERSION=$(GOIMPORTS_VERSION) \
		--build-arg MISSPELL_VERSION=$(MISSPELL_VERSION) --build-arg SQLC_VERSION=$(SQLC_VERSION) \
		--build-arg SHELLCHECK_VERSION=$(SHELLCHECK_VERSION) .

# The backup, restore and restore-drill scripts (scripts/backup) against a real PostgreSQL server, in the image the backup jobs run in
# (deploy/images/backup). It builds that image and starts a container, so it needs Podman or Docker: it is not in `make check`.
backup-test:
	sh scripts/backup/test.sh

# The image of the server, from the committed tree of HEAD alone: what is not committed never enters the build.
SERVER_IMAGE ?= localhost/launchway-server:dev
server-image:
	rm -rf bin/server-image && mkdir -p bin/server-image
	git archive --format=tar HEAD > bin/server-image.tar
	tar -x -f bin/server-image.tar -C bin/server-image
	podman build -f bin/server-image/deploy/images/server/Containerfile -t $(SERVER_IMAGE) bin/server-image

# The image of the Station, from the committed tree of HEAD alone, as the server's is.
STATION_IMAGE ?= localhost/launchway-station:dev
station-image:
	rm -rf bin/station-image && mkdir -p bin/station-image
	git archive --format=tar HEAD > bin/station-image.tar
	tar -x -f bin/station-image.tar -C bin/station-image
	podman build --format oci -f bin/station-image/deploy/images/station/Containerfile -t $(STATION_IMAGE) bin/station-image

# The image of the edge proxy (the chart's edgeProxy): two published images and nothing of this tree, so its build context is
# its own directory. Build it again whenever either digest moves, scan it and push it, as the other images.
EDGE_IMAGE ?= localhost/launchway-edge:dev
edge-image:
	podman build -f deploy/images/edge/Containerfile -t $(EDGE_IMAGE) deploy/images/edge

help:
	@echo "make backup-test  the backup, restore and restore-drill scripts against a real PostgreSQL in the image the jobs run in (needs Podman or Docker); not part of make check"
	@echo "make check     every gate, with the time each took: $(GATES)"
	@echo "make prepush   the same as make check"
	@echo "make check-browser  the gates that need a browser: $(BROWSER_GATES)"
	@echo "make daily     the daily gates, run once a day on main: $(DAILY_GATES)"
	@echo "make bench-jobs   the absolute figures of the job queue (jobs a second), against the recorded ones; not part of make check"
	@echo "make bench-api    the benchmarks of the API framework that are too slow for make check (the rate limiter at a million keys)"
	@echo "make judge     the judge against local main: the gates of main over main's protected files and this change's others"
	@echo "make judge-go  the judge in Go, built from main's commit, against local main"
	@echo "make test-runtime     the tests that need a container runtime (rootless Podman or Docker); not part of make check"
	@echo "make test-kubernetes  the tests that put steps in pods of the cluster of LAUNCHWAY_TEST_KUBECONFIG; not part of make check"
	@echo "make docs-site   the whole documentation site check (needs Node); not part of make check"
	@echo "make tools     install the pinned tools into bin/tools"
	@echo "make chart-check   helm lint, the committed renders and the refusals of deploy/chart; needs Helm, so not a gate"
	@echo "make GATE      one gate, for any GATE above"
	@echo "make timing    the periodic check of time of the expression package (every wall-clock bound, and the time of every function); not a gate"
	@echo "make fuzz      the fuzz tests of the expression package, FUZZTIME each (default 30s); not a gate"

check: tools
	@sh scripts/check.sh $(GATES)

# The daily gates, run by the daily job on main: `make daily`.
daily: tools
	@sh scripts/check.sh $(DAILY_GATES)

prepush: check

check-browser:
	@sh scripts/check.sh $(BROWSER_GATES)

# The gates, one name each, for the judge: it runs them one at a time and sees each one's exit status itself.
gates:
	@echo $(GATES)

# Fails at once, with the reason, when the toolchain go.mod names cannot be run.
toolchain:
	@sh scripts/ci/toolchain.sh check

# Not a gate: the check image has no Helm. The tests of the chart's renders are in `make test`; this renders the chart again.
chart-check:
	@sh deploy/chart-tests/check.sh

tools: toolchain $(TOOL_STAMPS) $(GATE_STAMP) web-tools

# What the web gates run with, in bin/tools/web: the pinned Node.js (SHA-256 checked) and the locked packages (hashes checked, no
# install scripts). It downloads only what is missing or changed.
web-tools:
	sh scripts/web/install.sh

# Compile everything the gates compile, so the judge can seed the build cache of a run from this cache (which only
# the judge's trusted step writes). Nothing is run: the test binaries are built and not started.
warm: tools
	go build ./...
	go vet ./...
	go test -timeout $(GO_TEST_TIMEOUT) -race -cover -vet=off -count=1 -run '^$$' $(TEST_PACKAGES)
	go test -timeout $(GO_TEST_TIMEOUT) -race -vet=off -count=1 $(ONE_CHECKER) -run '^$$' ./tools/archtest

# The step image carries the pinned tools (deploy/images/kernel-ci/Containerfile), each with a stamp that names its version and the
# toolchain it was built with. A tool that is there with exactly this version and toolchain is copied after its checksum (recorded when
# the image was built, in SHA256SUMS) is verified, and a mismatch fails the target; anything else is installed.
PREBUILT := /opt/kernel-ci/tools

# $(call go-tool,name,version,module path)
define go-tool
$(STAMPS)/$(1)-$(2)-$(GOTOOLCHAIN):
	@mkdir -p $(STAMPS) $(TOOLBIN)
	$(if $(wildcard $(PREBUILT)/stamps/$(1)-$(2)-$(GOTOOLCHAIN)),(cd $(PREBUILT) && grep " bin/$(1)$$$$" SHA256SUMS | sha256sum -c -) && cp -p $(PREBUILT)/bin/$(1) $(TOOLBIN)/$(1),GOBIN=$(TOOLBIN) GOWORK=off GOFLAGS= go install $(3)@$(2))
	@touch $$@
endef
$(eval $(call go-tool,golangci-lint,$(GOLANGCI_LINT_VERSION),github.com/golangci/golangci-lint/v2/cmd/golangci-lint))
$(eval $(call go-tool,govulncheck,$(GOVULNCHECK_VERSION),golang.org/x/vuln/cmd/govulncheck))
$(eval $(call go-tool,go-licenses,$(GO_LICENSES_VERSION),github.com/google/go-licenses/v2))
$(eval $(call go-tool,gitleaks,$(GITLEAKS_VERSION),github.com/zricethezav/gitleaks/v8))
$(eval $(call go-tool,goimports,$(GOIMPORTS_VERSION),golang.org/x/tools/cmd/goimports))
$(eval $(call go-tool,sqlc,$(SQLC_VERSION),github.com/sqlc-dev/sqlc/cmd/sqlc))
$(eval $(call go-tool,crane,$(CRANE_VERSION),github.com/google/go-containerregistry/cmd/crane))
$(eval $(call go-tool,misspell,$(MISSPELL_VERSION),github.com/golangci/misspell/cmd/misspell))

$(STAMPS)/shellcheck-$(SHELLCHECK_VERSION):
	@mkdir -p $(STAMPS) $(TOOLBIN)
	$(if $(wildcard $(PREBUILT)/stamps/shellcheck-$(SHELLCHECK_VERSION)),(cd $(PREBUILT) && grep " bin/shellcheck$$$$" SHA256SUMS | sha256sum -c -) && cp -p $(PREBUILT)/bin/shellcheck $(TOOLBIN)/shellcheck,sh scripts/security/install-shellcheck.sh $(TOOLBIN))
	@touch $@

# ---- the gates ---------------------------------------------------------------------------------

# Where the files with the build tag runtime are: vet and lint read these packages a second time, with the tag. Lint does not read
# those of cmd/server with the tag yet.
RUNTIME_TAGGED := ./station/... ./cmd/...
RUNTIME_LINTED := ./station/...

# gofmt and goimports would change nothing.
fmt: $(STAMPS)/goimports-$(GOIMPORTS_VERSION)-$(GOTOOLCHAIN)
	sh scripts/quality/go-hygiene.sh fmt

vet:
	sh scripts/quality/go-hygiene.sh vet
	go vet -tags runtime $(RUNTIME_TAGGED)

# go mod tidy would change nothing.
tidy:
	sh scripts/quality/go-hygiene.sh tidy

# The judge: the gates of main, run over main's protected files and this change's other files, in a clean
# environment (scripts/ci/judge.sh). It is not one of the gates: the pipeline runs it as its first step, taken
# from the target branch, and a change to a protected path needs the owner's approval (exit status 3).
# make reports any failure of a recipe as its own status 2, so this target prints the script's real status last (0, 1, 3 or 4);
# the pipeline calls the script directly and reads the status itself.
judge:
	@sh scripts/ci/judge.sh refs/heads/main; status=$$?; echo "judge: the script's exit status is $$status"; exit $$status

# The judge in Go (tools/judge), built from main's commit, never from this checkout, and run against main
# (scripts/ci/judge-go.sh). It prints the judge's exit status last, as `judge` does.
judge-go:
	@sh scripts/ci/judge-go.sh refs/heads/main; status=$$?; echo "judge-go: the judge's exit status is $$status"; exit $$status

# The judge itself, end to end, on a fresh clone: a README change passes (exit 0), a protected change needs the
# owner (exit 3). It is a daily gate (DAILY_GATES): not in `make check`, not in the pipeline of a change.
judge-e2e: tools
	sh scripts/ci/judge-e2e.sh

# The blob part's test of a real S3-compatible service, named by LAUNCHWAY_TEST_S3. A daily gate (DAILY_GATES); without a service
# it says it did not run and shows as skipped.
real-store:
	GO_TEST_TIMEOUT=$(GO_TEST_TIMEOUT) sh scripts/ci/real-store.sh

# The judge in Go (tools/judge), end to end: the lite fixture's scenarios, the comparison with judge.sh, and the full
# gate list of this repository. A daily gate (DAILY_GATES); the judge's other packages are in `test`.
judge-go-e2e: tools
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 ./tools/judge/e2e

# The Station's Vault reader against a real OpenBao server (a throwaway container, by digest; cmd/server/openbao_test.go, build tag runtime).
# Needs Podman or Docker. Not part of `test`: it is run on purpose, here and where a container can run.
openbao-test:
	@mkdir -p bin
	LAUNCHWAY_TEST_OPENBAO="$$(sh scripts/ci/test-openbao.sh ensure)" go test -timeout $(GO_TEST_TIMEOUT) -tags runtime -run RealOpenBao -count=1 -race ./cmd/server; status=$$?; sh scripts/ci/test-openbao.sh down; exit $$status

# The typed queries (sqlc) are generated from the .sql files beside their package, and the generated code is committed.
# `make generate` rewrites it; this gate fails when the committed code differs from what the queries generate.
# The call tables of the wall suite (tools/walltable) are generated from the same sqlc output, one for each module's queries
# package (found from sqlc.yaml, not listed here), and checked by the same gate.
generated: $(STAMPS)/sqlc-$(SQLC_VERSION)-$(GOTOOLCHAIN) $(STAMPS)/goimports-$(GOIMPORTS_VERSION)-$(GOTOOLCHAIN) $(GATE_STAMP)
	sh scripts/quality/generated.sh
	go run ./cmd/server contract | diff -u api/openapi.yaml -
	sh scripts/web/gate.sh generated
	$(TOOLBIN)/walltable -check
	$(TOOLBIN)/inventory -check

generate: $(STAMPS)/sqlc-$(SQLC_VERSION)-$(GOTOOLCHAIN) $(STAMPS)/goimports-$(GOIMPORTS_VERSION)-$(GOTOOLCHAIN) $(GATE_STAMP)
	sqlc generate
	sh scripts/quality/format-generated.sh
	go run ./cmd/server contract > api/openapi.yaml.new && mv api/openapi.yaml.new api/openapi.yaml
	sh scripts/web/gate.sh generate
	$(TOOLBIN)/walltable
	$(TOOLBIN)/inventory

# The data inventory (docs/reference/data-inventory.md) is written from the classes declared in the migrations and the kinds of store in
# quality/stores.json, never by hand; the generated gate fails when the committed page differs from what this writes.
data-inventory: $(GATE_STAMP)
	$(TOOLBIN)/inventory

# Import rules, banned calls, forbidden comments, tolerated-list files, the pipeline against this file, and the
# migration check (which migrates into a throwaway PostgreSQL).
# These two packages run here and nowhere else (the test gate leaves them out), under the same coverage floor.
ARCH_PACKAGES := ./tools/archtest ./tools/migcheck
ARCH_REPORT := $(CURDIR)/bin/coverage-arch.txt
# go/types has a data race between Checker.isComplete and Named.unpack when packages that share imported types are checked side
# by side (https://go.dev/issue/81122, open in go1.27.5). The package loader takes the number of its checkers from GOMAXPROCS
# when it is initialised, so the test binaries of the arch gate, and nothing that builds them, run on one.
ONE_CHECKER := -exec 'env GOMAXPROCS=1'
arch: $(GATE_STAMP)
	@mkdir -p bin
	$(PG) go test -timeout $(GO_TEST_TIMEOUT) -count=1 -race -cover $(ONE_CHECKER) $(ARCH_PACKAGES) > $(ARCH_REPORT) 2>&1 || { cat $(ARCH_REPORT); exit 1; }
	@cat $(ARCH_REPORT)
	$(TOOLBIN)/covercheck quality/rules.json < $(ARCH_REPORT)

lint: $(STAMPS)/golangci-lint-$(GOLANGCI_LINT_VERSION)-$(GOTOOLCHAIN) $(GATE_STAMP)
	sh scripts/quality/lint-go.sh
	golangci-lint run --config .golangci.yml --build-tags runtime $(RUNTIME_LINTED)

lint-shell: $(STAMPS)/shellcheck-$(SHELLCHECK_VERSION)
	sh scripts/quality/lint-shell.sh

# Relative links and anchors in the Markdown, and spelling.
docs: $(STAMPS)/misspell-$(MISSPELL_VERSION)-$(GOTOOLCHAIN) $(GATE_STAMP)
	$(TOOLBIN)/doccheck .
	sh scripts/quality/spell.sh

# The whole documentation site: its status file, build, links, outside loads and spelling (npm run check in docs/). It needs Node
# and installs the packages pinned in docs/package-lock.json without running their install scripts, then removes them again
# whatever the result (docs/tools/site-check.sh). It is not part of check: it runs on pull requests and before every deploy of the
# site (.github/workflows/docs.yml and docs-pages.yml).
docs-site:
	sh docs/tools/site-check.sh

vulncheck: $(STAMPS)/govulncheck-$(GOVULNCHECK_VERSION)-$(GOTOOLCHAIN)
	sh scripts/security/vulncheck.sh

licenses: $(STAMPS)/go-licenses-$(GO_LICENSES_VERSION)-$(GOTOOLCHAIN)
	sh scripts/security/licenses.sh

secrets: $(STAMPS)/gitleaks-$(GITLEAKS_VERSION)-$(GOTOOLCHAIN)
	sh scripts/security/secrets.sh

# The web gates. Each target only calls scripts/web/gate.sh NAME, which runs web/gates/NAME.ts with the Node.js and packages of
# bin/tools/web (see web-tools). Each gate first proves on its fixtures (web/gates/fixtures) that it refuses what it must refuse,
# then checks the application. All but web-audit run without the network.
web-format:
	sh scripts/web/gate.sh format

web-lint:
	sh scripts/web/gate.sh lint

web-types:
	sh scripts/web/gate.sh types

web-unused:
	sh scripts/web/gate.sh unused

web-design:
	sh scripts/web/gate.sh design

web-test:
	sh scripts/web/gate.sh test

web-build:
	sh scripts/web/gate.sh build

web-dependencies:
	sh scripts/web/gate.sh dependencies

# The advisories of the locked packages, from the registry (npm audit): the one web gate that needs the network.
web-audit:
	sh scripts/web/gate.sh audit

# The browser smoke test of the built application. It needs a Chromium: the one of WEB_CHROME, else the one playwright-core finds
# in its browser directory. It downloads none.
web-e2e:
	sh scripts/web/gate.sh e2e

# Every test (except tools/archtest and tools/migcheck, which the arch gate runs) under the race detector, then the
# coverage floor of quality/rules.json: no package below it.
# This includes the self-tests that prove each gate refuses a violation. When the suite is large, the
# packages are dealt into shards here, and a test checks that each package is in exactly one shard.
COVERAGE_REPORT := $(CURDIR)/bin/coverage.txt
# The fuzz target of the envelope parser runs in the test gate on its seed inputs and on a fixed set of mutations (a plain test,
# which writes nothing to the fuzz cache); `make fuzz-crypt` is the open-ended run, outside the gates: FUZZ_LONG=10m make fuzz-crypt.
FUZZ_LONG ?= 5m
TEST_PACKAGES = $(shell go list ./... | grep -v -e '/tools/archtest$$' -e '/tools/migcheck$$' -e '/tools/judge/e2e$$')
# A package whose tests take long runs split into shards side by side (scripts/ci/shard-test.sh): the same tests, the same race
# detector, the same coverage. TEST_SHARDS is the number of processes; each takes its own memory and one test at a time.
SHARDED := ./cmd/server
# A number, not one worked out from the machine: a container reads the processors of its host, not its own share. The pipeline's
# test step runs with this one (3 processors, 8 GiB; a shard is one process of a few hundred megabytes); set another for a run.
TEST_SHARDS ?= 4
SHARD_REPORT := $(CURDIR)/bin/coverage-shards.txt
# These load several packages with their types (ONE_CHECKER says why that needs one processor).
ONE_CHECKER_PACKAGES := ./internal/testlib/wall/example ./tools/walltable ./tools/walltable/gen
UNSHARDED_PACKAGES = $(filter-out github.com/jk-magic-creations/launchway-kernel/cmd/server $(patsubst ./%,github.com/jk-magic-creations/launchway-kernel/%,$(ONE_CHECKER_PACKAGES)),$(TEST_PACKAGES))
# Longer fuzzing of the expression package than `make check` does (which only runs the seed inputs). Not a gate.
FUZZTIME ?= 30s
fuzz:
	go test -timeout $(GO_TEST_TIMEOUT) ./kernel/expression -run '^$$' -fuzz '^FuzzCheck$$' -fuzztime $(FUZZTIME)
	go test -timeout $(GO_TEST_TIMEOUT) ./kernel/expression -run '^$$' -fuzz '^FuzzEval$$' -fuzztime $(FUZZTIME)
	go test -timeout $(GO_TEST_TIMEOUT) ./modules/toggles/eval -run '^$$' -fuzz '^FuzzEvaluate$$' -fuzztime $(FUZZTIME)
	go test -timeout $(GO_TEST_TIMEOUT) ./modules/toggles/eval -run '^$$' -fuzz '^FuzzCompareSemver$$' -fuzztime $(FUZZTIME)
	go test -timeout $(GO_TEST_TIMEOUT) ./modules/toggles/eval -run '^$$' -fuzz '^FuzzBucket$$' -fuzztime $(FUZZTIME)

# The periodic check of time for the expression package (not a gate, not part of make check): every bound of wall-clock
# time in its tests is judged, and every function of its table is held to the time its charge allows (median of nine runs).
# The gate judges no time, because time on a loaded machine is not a number a gate can be built on. Run it on a quiet machine.
timing:
	LAUNCHWAY_TIMING=1 go test -timeout $(GO_TEST_TIMEOUT) -p 1 -count=1 ./kernel/expression
# The absolute figures of the job queue, alone on the machine: it prints jobs a second for each case and fails one far below the
# figure recorded in kernel/jobs/operate/testdata/bench-figures.txt. It is not a gate: the tests count trips to the database.
bench-jobs: tools
	$(PG) go test -timeout $(GO_TEST_TIMEOUT) -count=1 -run '^$$' -bench . -benchtime=1x ./kernel/jobs/operate

# The benchmarks of the API framework that are too slow for the blocking check: the rate limiter at a million keys. They are
# not a gate; run them before changing the limiter, and compare.
bench-api: tools
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -run '^$$' -bench . -benchtime=1x ./kernel/api/

# The long run of the fuzz target of the envelope parser. It is not a gate: a crash it finds is added to testdata/fuzz as a failing input.
fuzz-crypt: tools
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -run '^$$' -fuzz '^FuzzParse$$' -fuzztime=$(FUZZ_LONG) ./kernel/crypt

# The long runs of the fuzz targets of the passkey readers (canonical CBOR and authenticator data). Not a gate, like fuzz-crypt: the
# test gate runs their checks on their seeds and on a fixed set of mutations.
# test-runtime runs the tests that need a container runtime (tag runtime): they fail, never skip, when no runtime socket answers. Some
# run a Station's own program in a container, which is built for them here, static, as the released one is. A step writes to its
# workspace only where the root of its container is the Station's user, so they want rootless Podman or Docker.
TEST_STATION := $(CURDIR)/bin/launchway-station-test
test-runtime: tools $(STAMPS)/crane-$(CRANE_VERSION)-$(GOTOOLCHAIN)
	CGO_ENABLED=0 go build -trimpath -o $(TEST_STATION) ./cmd/station
	$(PG) LAUNCHWAY_TEST_STATION_BINARY=$(TEST_STATION) go test -timeout $(GO_TEST_TIMEOUT) -tags runtime -count=1 -race ./station/container ./cmd/server -run '^TestReal|^TestAStationRuns|^TestTwoStations'

# test-kubernetes runs the tests that put steps in pods (tag runtime). They fail, never skip, without LAUNCHWAY_TEST_KUBECONFIG, the
# kubeconfig of a cluster made for them: kind create cluster --name steps --kubeconfig FILE. The machine's own context is never used.
test-kubernetes:
	go test -timeout $(GO_TEST_TIMEOUT) -tags runtime -count=1 -race ./station/kubernetes -run '^TestReal'

fuzz-webauthn: tools
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -run '^$$' -fuzz '^FuzzCBOR$$' -fuzztime=$(FUZZ_LONG) ./kernel/access/webauthn
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -run '^$$' -fuzz '^FuzzAuthData$$' -fuzztime=$(FUZZ_LONG) ./kernel/access/webauthn

test: tools
	@mkdir -p bin
	@export $(PG); \
	sh scripts/ci/shard-test.sh $(SHARDED) $(TEST_SHARDS) $(GO_TEST_TIMEOUT) tools/shardtest/cmd-server-times.txt > $(SHARD_REPORT) 2>&1 & shards=$$!; \
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -race -cover $(UNSHARDED_PACKAGES) > $(COVERAGE_REPORT) 2>&1; rest=$$?; \
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 -race -cover $(ONE_CHECKER) $(ONE_CHECKER_PACKAGES) >> $(COVERAGE_REPORT) 2>&1 || rest=1; \
	wait $$shards; sharded=$$?; cat $(SHARD_REPORT) >> $(COVERAGE_REPORT); \
	[ $$rest -eq 0 ] && [ $$sharded -eq 0 ] || { cat $(COVERAGE_REPORT); exit 1; }
	@cat $(COVERAGE_REPORT)
	$(TOOLBIN)/covercheck quality/rules.json < $(COVERAGE_REPORT)
	@# The tests of memory and allocation of the expression package do not run under the race detector (it allocates more), so
	@# the package runs once more, plain. No time is judged in either run.
	go test -timeout $(GO_TEST_TIMEOUT) -count=1 ./kernel/expression
