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
	-X $(MODULE)/internal/version.Date=$(DATE)

COVERAGE := coverage.out

.DEFAULT_GOAL := help
.PHONY: help build run install uninstall test test-race coverage vet fmt fmt-check lint tidy tidy-check check clean

help: ## Lista os targets disponíveis
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Compila o binário em bin/mestrion
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/$(APP)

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
