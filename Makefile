# code-reader: four commands. Wails CLI is pinned and run from the module
# cache (go run pkg@version); nothing is installed globally.
#
#   make dev [REPO=<folder>]   run the app with live reload (opens a window)
#   make build                 build/bin/code-reader.app
#   make test                  Go core tests + screen unit tests
#   make typo                  typography regression against step 0 a
#
# Development and tests keep settings and temporary files under .scratch/.

WAILS_VERSION := v2.17.4
WAILS := go run github.com/wailsapp/wails/v2/cmd/wails@$(WAILS_VERSION)
SCRATCH := $(CURDIR)/.scratch
STAMP := $(shell date +%Y%m%d-%H%M%S)
NPM := npm --prefix frontend --cache $(SCRATCH)/npm-cache --no-audit --no-fund

.PHONY: dev build test typo frontend deps e2e size

deps: frontend/node_modules/.package-lock.json

frontend/node_modules/.package-lock.json: frontend/package-lock.json
	$(NPM) ci

frontend: deps
	$(NPM) run build

dev: deps
	mkdir -p $(SCRATCH)/data-dev
	CODE_READER_DATA_DIR=$(SCRATCH)/data-dev $(WAILS) dev $(if $(REPO),-appargs "$(abspath $(REPO))")

build: deps
	mkdir -p $(SCRATCH)/build-$(STAMP)
	TMPDIR=$(SCRATCH)/build-$(STAMP) $(WAILS) build -trimpath
	zsh tools/e2e/release_policy.sh build/bin/code-reader.app/Contents/MacOS/code-reader policy-$(STAMP)
	@echo "built: build/bin/code-reader.app"

test: deps
	mkdir -p $(SCRATCH)/test-$(STAMP)/tmp $(SCRATCH)/test-$(STAMP)/data
	test -e frontend/dist/.gitkeep || $(NPM) run build
	TMPDIR=$(SCRATCH)/test-$(STAMP)/tmp CODE_READER_DATA_DIR=$(SCRATCH)/test-$(STAMP)/data go test $$(go list ./... | grep -v '/internal/lsp$$')
	CODE_READER_DATA_DIR=$(SCRATCH)/test-$(STAMP)/data zsh tools/lsptest.sh $(SCRATCH)/test-$(STAMP)/lsp
	TMPDIR=$(SCRATCH)/test-$(STAMP)/tmp go test -tags dev ./internal/webpolicy
	TMPDIR=$(SCRATCH)/test-$(STAMP)/tmp $(NPM) test

typo: frontend
	zsh tools/typo/run.sh typo-$(STAMP)

# Not part of the four commands; used for the report.
e2e: frontend
	zsh tools/e2e/run.sh e2e-$(STAMP)
	zsh tools/e2e/lsp.sh lsp-$(STAMP)
	zsh tools/e2e/titlebar.sh titlebar-$(STAMP)
	zsh tools/e2e/overlays.sh overlays-$(STAMP)
	zsh tools/e2e/relations.sh relations-$(STAMP)
	zsh tools/e2e/modules.sh modules-$(STAMP)
	zsh tools/e2e/reading.sh reading-$(STAMP)
	zsh tools/e2e/author.sh author-$(STAMP)
	zsh tools/e2e/lock.sh lock-$(STAMP)
	zsh tools/e2e/chat.sh chat-$(STAMP)
	zsh tools/e2e/changes.sh changes-$(STAMP)
	zsh tools/e2e/commits.sh commits-$(STAMP)
	zsh tools/e2e/reasons.sh reasons-$(STAMP)
	zsh tools/e2e/shell.sh shell-$(STAMP)
	zsh tools/e2e/surface.sh surface-$(STAMP)
	zsh tools/e2e/library.sh library-$(STAMP)
	zsh tools/e2e/dev.sh dev-$(STAMP)

size: frontend
	zsh tools/size/run.sh size-$(STAMP)
	zsh tools/size/lsp.sh lsp-$(STAMP)
	zsh tools/size/relations.sh relations-$(STAMP)
	zsh tools/size/reading.sh reading-$(STAMP)
	zsh tools/size/changes.sh changes-$(STAMP)
	zsh tools/size/commits.sh commits-$(STAMP)
	zsh tools/size/modules.sh modules-rust-$(STAMP) rust
	zsh tools/size/modules.sh modules-python-$(STAMP) python
