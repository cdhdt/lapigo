.PHONY: all build build-all test test-race fmt fmt-check vet lint check clean

GO      ?= go
PKGS    := ./...
BIN     := bin/lapigo

all: check

# build-all compiles every package, which is what CI does and what `check`
# needs. `build` links the CLI binary and only works once cmd/lapigo exists
# (build order step 9), so it is deliberately not part of `check`.
build-all:
	$(GO) build $(PKGS)

build:
	$(GO) build -o $(BIN) ./cmd/lapigo

# -count=1 everywhere: Go caches test results by package content, so a cached
# "ok" after a change elsewhere is indistinguishable from a real pass.
test:
	$(GO) test -count=1 $(PKGS)

test-race:
	$(GO) test -count=1 -race $(PKGS)

# A package that regenerates goldens declares its own `update` flag
# (`flag.Bool("update", ...)` in a _test.go file). `go test -update` hands the
# flag to every package it runs, and a package without the declaration dies with
# "flag provided but not defined: -update" before running a test. So `golden`
# runs only the packages whose test files declare it.
#
# That set is computed, not listed: go list names the test files of the module
# (so .claude/worktrees and testdata are never walked), grep keeps those that
# declare the flag, and the directory of each is the package to run. A new
# package gets picked up the day its golden test is written, without anyone
# editing this file. The one convention to follow: declare the flag with the
# literal `flag.Bool("update", ...)`. Any other spelling is invisible here, and
# the empty-set check below does not catch a package that is merely absent.
#
# `=` and not `:=`, so the go list and grep only run when `golden` does.
GOLDEN_TEST_FILES = $(shell $(GO) list -f '{{$$d := .Dir}}{{range .TestGoFiles}}{{$$d}}/{{.}} {{end}}{{range .XTestGoFiles}}{{$$d}}/{{.}} {{end}}' $(PKGS))
GOLDEN_FLAG       = flag\.Bool("update"
GOLDEN_PKGS       = $(sort $(patsubst %/,%,$(dir $(shell grep -l '$(GOLDEN_FLAG)' $(GOLDEN_TEST_FILES)))))

# Regenerate golden files, then review the diff before committing.
golden:
	@pkgs="$(GOLDEN_PKGS)"; \
	if [ -z "$$pkgs" ]; then \
		echo 'golden: no package declares flag.Bool("update", ...) in a _test.go file' >&2; exit 1; \
	fi; \
	echo "golden: $$pkgs"; \
	$(GO) test -count=1 $$pkgs -run 'Golden' -update

fmt:
	$(GO) run golang.org/x/tools/cmd/goimports@latest -w .

fmt-check:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet $(PKGS)

lint:
	$(GO) run honnef.co/go/tools/cmd/staticcheck@2025.1.1 $(PKGS)

# check must run everything CI runs, in the same order. It did not include
# lint, so a staticcheck failure reached develop with a green local check and a
# red pipeline nobody looked at. If CI gains a step, it gains one here too.
check: fmt-check vet lint test-race build-all

clean:
	rm -rf bin
