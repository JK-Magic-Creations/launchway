# One definition of every gate. `make check` runs them all, in this order; the pipeline
# (.launchway/pipeline.yaml) calls the same targets, and a test in tools/archtest fails when
# the two lists differ. Nothing here may ignore a failure.

# No target may ask a person for a username, password or passphrase.
unexport SSH_ASKPASS
export GIT_ASKPASS := /bin/false
export GIT_TERMINAL_PROMPT := 0
export SSH_ASKPASS_REQUIRE := never

SHELL := /bin/sh
.DEFAULT_GOAL := help

# The gates, in the order `make check` runs them: the quick ones first, then the tests.
GATES := fmt vet tidy arch lint lint-shell docs vulncheck licenses secrets test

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

TOOLS := $(CURDIR)/bin/tools
TOOLBIN := $(TOOLS)/bin
STAMPS := $(TOOLS)/stamps
export PATH := $(TOOLBIN):$(PATH)

TOOL_STAMPS := $(STAMPS)/golangci-lint-$(GOLANGCI_LINT_VERSION) $(STAMPS)/govulncheck-$(GOVULNCHECK_VERSION) \
	$(STAMPS)/go-licenses-$(GO_LICENSES_VERSION) $(STAMPS)/gitleaks-$(GITLEAKS_VERSION) \
	$(STAMPS)/goimports-$(GOIMPORTS_VERSION) $(STAMPS)/misspell-$(MISSPELL_VERSION) \
	$(STAMPS)/shellcheck-$(SHELLCHECK_VERSION)

.PHONY: help check prepush judge tools $(GATES)

help:
	@echo "make check     every gate, with the time each took: $(GATES)"
	@echo "make prepush   the same as make check"
	@echo "make judge     the judge against local main: the gates of main over main's protected files and this change's others"
	@echo "make tools     install the pinned tools into bin/tools"
	@echo "make GATE      one gate, for any GATE above"

check: tools
	@sh scripts/check.sh $(GATES)

prepush: check

tools: $(TOOL_STAMPS)

# $(call go-tool,name,version,module path)
define go-tool
$(STAMPS)/$(1)-$(2):
	@mkdir -p $(STAMPS)
	GOBIN=$(TOOLBIN) GOWORK=off GOFLAGS= go install $(3)@$(2)
	@touch $$@
endef
$(eval $(call go-tool,golangci-lint,$(GOLANGCI_LINT_VERSION),github.com/golangci/golangci-lint/v2/cmd/golangci-lint))
$(eval $(call go-tool,govulncheck,$(GOVULNCHECK_VERSION),golang.org/x/vuln/cmd/govulncheck))
$(eval $(call go-tool,go-licenses,$(GO_LICENSES_VERSION),github.com/google/go-licenses/v2))
$(eval $(call go-tool,gitleaks,$(GITLEAKS_VERSION),github.com/zricethezav/gitleaks/v8))
$(eval $(call go-tool,goimports,$(GOIMPORTS_VERSION),golang.org/x/tools/cmd/goimports))
$(eval $(call go-tool,misspell,$(MISSPELL_VERSION),github.com/golangci/misspell/cmd/misspell))

$(STAMPS)/shellcheck-$(SHELLCHECK_VERSION):
	@mkdir -p $(STAMPS)
	sh scripts/security/install-shellcheck.sh $(TOOLBIN)
	@touch $@

# ---- the gates ---------------------------------------------------------------------------------

# gofmt and goimports would change nothing.
fmt: $(STAMPS)/goimports-$(GOIMPORTS_VERSION)
	sh scripts/quality/go-hygiene.sh fmt

vet:
	sh scripts/quality/go-hygiene.sh vet

# go mod tidy would change nothing.
tidy:
	sh scripts/quality/go-hygiene.sh tidy

# The judge: the gates of main, run over main's protected files and this change's other files, in a clean
# environment (scripts/ci/judge.sh). It is not one of the gates: the pipeline runs it as its first step, taken
# from the target branch, and a change to a protected path needs the owner's approval (exit status 3).
judge:
	sh scripts/ci/judge.sh refs/heads/main

# Import rules, banned calls, forbidden comments, tolerated-list files, the pipeline against this file.
# This is the only place tools/archtest runs; the test gate leaves it out.
arch:
	go test -count=1 -race ./tools/archtest

lint: $(STAMPS)/golangci-lint-$(GOLANGCI_LINT_VERSION)
	sh scripts/quality/lint-go.sh

lint-shell: $(STAMPS)/shellcheck-$(SHELLCHECK_VERSION)
	sh scripts/quality/lint-shell.sh

# Relative links and anchors in the Markdown, and spelling.
docs: $(STAMPS)/misspell-$(MISSPELL_VERSION)
	go run ./tools/doccheck .
	sh scripts/quality/spell.sh

vulncheck: $(STAMPS)/govulncheck-$(GOVULNCHECK_VERSION)
	sh scripts/security/vulncheck.sh

licenses: $(STAMPS)/go-licenses-$(GO_LICENSES_VERSION)
	sh scripts/security/licenses.sh

secrets: $(STAMPS)/gitleaks-$(GITLEAKS_VERSION)
	sh scripts/security/secrets.sh

# Every test (except tools/archtest, which the arch gate runs) under the race detector, then the coverage
# floor of quality/rules.json: no package below it.
# This includes the self-tests that prove each gate refuses a violation. When the suite is large, the
# packages are dealt into shards here, and a test checks that each package is in exactly one shard.
COVERAGE_REPORT := $(CURDIR)/bin/coverage.txt
TEST_PACKAGES = $(shell go list ./... | grep -v '/tools/archtest$$')
test: tools
	@mkdir -p bin
	go test -count=1 -race -cover $(TEST_PACKAGES) > $(COVERAGE_REPORT) 2>&1 || { cat $(COVERAGE_REPORT); exit 1; }
	@cat $(COVERAGE_REPORT)
	go run ./tools/covercheck quality/rules.json < $(COVERAGE_REPORT)
