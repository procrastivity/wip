SHELL := bash

# Build output is ignored scratch state. The Makefile, the workflows and the
# release scripts all take this one name; change the default in all of them.
DIST ?= dist

# --match keeps the stamp inside the release tag namespace, the same one
# cliff.toml selects with tag_pattern (C6.2). Without it `git describe`
# also picks up milestone tags like `phase-1`, and a build stamps
# `phase-1-10-gabc1234` — a version string that matches no release.
# The glob 'v[0-9]*.[0-9]*.[0-9]*' wants three dotted parts, and --exclude
# 'v*[!0-9.]*' drops any tag with a character other than a digit or a dot,
# so rc tags (v1.2.3-rc1) never become the stamp; bin-vX.Y.Z never matched
# the v glob. It differs from the cliff regex only for extra dot segments
# (v1.2.3.4); contrib/release cuts only regex-valid tags.
# contrib/release and contrib/publish-unstable use this same pair; keep them
# in step (contrib/promote-stable runs no describe; its comment names it).
# There is no --always: on an untagged repo describe fails and VERSION is
# `dev`, not a bare commit sha (the commit is stamped separately, in COMMIT).
VERSION := $(shell git describe --tags --match 'v[0-9]*.[0-9]*.[0-9]*' --exclude 'v*[!0-9.]*' --dirty 2>/dev/null || echo dev)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

# Every shell script the repo carries. wip's pre-commit hooks check no
# shell files at all, so this list is the only shell gate — `make lint`,
# and so CI's lint job, checks it in full.
SHELLCHECK_FILES := .envrc .agents/setup .agents/resume contrib/check-commit-msg contrib/check-gofumpt contrib/release contrib/promote-stable contrib/publish-unstable contrib/update-vendor-hash contrib/lib/binary-flake.sh scripts/install.sh scripts/sync-mapped.sh

.PHONY: deps fmt lint test race test-registration test-sync-local test-sync-integration check hooks build cross-compile changelog release-notes

fmt:
	gofumpt -w .

deps:
	go mod tidy
	contrib/update-vendor-hash || [ $$? -eq 1 ]

lint:
	shellcheck -x $(SHELLCHECK_FILES)
	golangci-lint run

test:
	go test ./...

# -race needs cgo, so set it here: CI may export CGO_ENABLED=0 for every job.
# -timeout is per package. internal/store runs its tests serially and takes
# about 30 minutes under -race on a GitHub runner, three times go test's
# default of 10 minutes. Keep this below the unstable job's timeout-minutes,
# so a hung test panics with a stack dump before the runner kills the job.
race:
	CGO_ENABLED=1 go test -race -timeout 60m ./...

test-registration:
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py' -v

# PHP-independent built-client checks. Python 3 supplies a real POSIX PTY.
test-sync-local:
	go test ./internal/cli -run '^TestSync' -count=1 -v -timeout=2m
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_sync_mapped.py' -v

# Unlike optional developer runs, designated acceptance cannot skip Laravel.
# Fixture creation/migration also fails hard if PHP/vendor/PostgreSQL is absent.
test-sync-integration:
	WIP_EXCHANGE_REQUIRED=1 go test -tags sharedstoreexperiment ./internal/store ./internal/readsurface -count=1 -v -timeout=8m

# The abandoned pinned-plan process acceptance is retired. Ordinary checks
# need no private Model/Workplan inputs or per-test exclusion. Real Laravel
# acceptance remains a separate, required test-sync-integration target.
check: lint test

# Both stages explicitly: .pre-commit-config.yaml declares a commit-msg
# hook, and a bare `pre-commit install` wires only the pre-commit stage,
# leaving the conventional-commit check configured but never firing.
hooks:
	pre-commit install --hook-type pre-commit --hook-type commit-msg

# CGO_ENABLED=0 everywhere in this file (and in CI, and in the Nix package) is
# load-bearing, not a default we happened to keep: it's what makes the
# single-static-binary/cross-compile promise (packaging commitment 1) hold
# regardless of later dependency choices. In particular it constrains
# store-fork/schema's eventual SQLite driver to a pure-Go implementation
# (e.g. modernc.org/sqlite), never mattn/go-sqlite3.
build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/wip ./cmd/wip

cross-compile:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/wip-darwin-arm64 ./cmd/wip
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/wip-linux-amd64  ./cmd/wip

# CHANGELOG.md is generated per-release, never committed (step-01 finding
# (d)): the tag is the only human action, and git-cliff derives everything
# else from the conventional-commit history. `changelog` writes the full
# history for attachment as a release asset; `release-notes` writes just the
# slice belonging to TAG, header-stripped, for the GitHub release body.
changelog:
	mkdir -p $(DIST)
	git-cliff --output $(DIST)/CHANGELOG.md

# TAG may name a tag that already exists (CI, where the push of the tag is
# what started us) or one about to be cut (a local dry run before tagging).
# Those need different git-cliff selections, so probe for the ref first.
release-notes:
	@test -n "$(TAG)" || { echo "error: TAG is required, e.g. make release-notes TAG=v0.1.0" >&2; exit 1; }
	@mkdir -p $(DIST)
	@if git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null; then \
		git-cliff --current --strip header --output $(DIST)/RELEASE_NOTES.md; \
	else \
		git-cliff --unreleased --tag "$(TAG)" --strip header --output $(DIST)/RELEASE_NOTES.md; \
	fi
