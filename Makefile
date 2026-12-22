APP       := mestrion
MODULE    := github.com/winstonajr/mestrion
BIN_DIR   := bin
BIN       := $(BIN_DIR)/$(APP)
GO        ?= go
PREFIX    ?= $(HOME)/.local
DESTDIR   ?=
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT    ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE      ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT) \
	-X $(MODULE)/internal/version.Date=$(DATE) \
	-X $(MODULE)/internal/version.Source=source

COVERAGE := coverage.out

.DEFAULT_GOAL := help
.PHONY: help build build-fakeagent demos run install uninstall test test-race coverage coverage-check bench-backup vet fmt fmt-check lint tidy tidy-check check clean

help: ## Lista os targets disponíveis
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Compila o binário em bin/mestrion
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/$(APP)

build-fakeagent: ## Compila o agente ACP fake para testes e demos
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -o $(BIN_DIR)/fakeagent ./cmd/fakeagent

demos: build build-fakeagent ## Gera os GIFs de demonstração usando VHS e o agente fake
	@command -v vhs >/dev/null 2>&1 || { echo "VHS is required; install https://github.com/charmbracelet/vhs"; exit 1; }
	@set -eu; demo_dir=$$(mktemp -d "$${TMPDIR:-/tmp}/mestrion-demos.XXXXXX"); \
	trap 'rm -rf "$$demo_dir"' EXIT; \
	mkdir -p "$$demo_dir/bin" "$$demo_dir/home-backup" "$$demo_dir/home-tui" "$$demo_dir/home-compact"; \
	cp -R testdata/demo-home/. "$$demo_dir/home-backup/"; \
	cp -R testdata/demo-home/. "$$demo_dir/home-tui/"; \
	cp -R testdata/demo-home/. "$$demo_dir/home-compact/"; \
	ln -s "$(CURDIR)/$(BIN)" "$$demo_dir/bin/msn"; \
	for bin in claude-agent-acp codex-acp agy opencode copilot; do \
		ln -s "$(CURDIR)/$(BIN_DIR)/fakeagent" "$$demo_dir/bin/$$bin"; \
	done; \
	PATH="$$demo_dir/bin:$$PATH" HOME="$$demo_dir/home-backup" MESTRION_AGENT=claude MESTRION_LANG=en MESTRION_NO_UPDATE=1 \
		vhs docs/media/tapes/demo-backup.tape; \
	PATH="$$demo_dir/bin:$$PATH" HOME="$$demo_dir/home-tui" MESTRION_AGENT=claude MESTRION_LANG=en MESTRION_NO_UPDATE=1 \
		vhs docs/media/tapes/demo-tui.tape; \
	PATH="$$demo_dir/bin:$$PATH" HOME="$$demo_dir/home-compact" MESTRION_AGENT=claude MESTRION_LANG=en MESTRION_NO_UPDATE=1 \
		vhs docs/media/tapes/demo-tui-compact.tape

run: build ## Executa o binário (use ARGS="..." para passar flags)
	$(BIN) $(ARGS)

install: build ## Instala o binário em $(PREFIX)/bin
	install -Dm755 $(BIN) $(DESTDIR)$(PREFIX)/bin/$(APP)
	@if command -v msn >/dev/null 2>&1 || [ -e "$(DESTDIR)$(PREFIX)/bin/msn" ] || [ -L "$(DESTDIR)$(PREFIX)/bin/msn" ]; then \
		echo "msn já existe no PATH ou no destino; alias ignorado."; \
	else \
		ln -s "$(APP)" "$(DESTDIR)$(PREFIX)/bin/msn"; \
	fi

uninstall: ## Remove o binário instalado
	rm -f $(DESTDIR)$(PREFIX)/bin/$(APP)
	@if [ -L "$(DESTDIR)$(PREFIX)/bin/msn" ] && [ "$$(readlink "$(DESTDIR)$(PREFIX)/bin/msn")" = "$(APP)" ]; then \
		rm -f "$(DESTDIR)$(PREFIX)/bin/msn"; \
	fi

test: ## Roda os testes unitários
	$(GO) test ./...

test-race: ## Roda os testes com o detector de data races
	$(GO) test -race ./...

coverage: ## Gera relatório de cobertura em coverage.html
	$(GO) test -coverprofile=$(COVERAGE) ./...
	$(GO) tool cover -func=$(COVERAGE)
	$(GO) tool cover -html=$(COVERAGE) -o coverage.html

coverage-check: ## Falha se a cobertura total ficar abaixo do piso de 65%
	$(GO) test -coverprofile=$(COVERAGE) ./...
	python3 .github/scripts/check-coverage.py $(COVERAGE) --minimum 65

bench-backup: ## Roda benchmarks de backup e verificação de arquivos
	$(GO) test -run='^$$' -bench=. -benchmem ./internal/backup

vet: ## Roda o go vet
	$(GO) vet ./...

fmt: ## Formata o código com gofmt
	gofmt -w .

fmt-check: ## Verifica se o código está formatado
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "Arquivos precisam de gofmt:"; \
		echo "$$files"; \
		exit 1; \
	fi

lint: fmt-check vet ## Roda gofmt-check, go vet e golangci-lint (se instalado)
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint não encontrado; usando apenas go vet e gofmt."; \
	fi

tidy: ## Organiza go.mod/go.sum
	$(GO) mod tidy

tidy-check: ## Verifica se go.mod/go.sum estão em dia
	$(GO) mod tidy -diff

check: fmt-check vet test ## Roda as verificações de CI (fmt, vet, testes)

clean: ## Remove artefatos de build e cobertura
	rm -rf $(BIN_DIR) $(COVERAGE) coverage.html
