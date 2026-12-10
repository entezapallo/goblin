SHELL := /bin/bash

.DEFAULT_GOAL := build
BINDIR := _build
BINARIES := gash summon goblin gguard raven orb grimoire
# Único formato de yqlib excluido del build: lua (meter el runtime de
# gopher-lua en un parser de datos sin caso de uso en pipelines). El resto
# de formatos yq queda intacto: yq es la navaja suiza autocontenida del
# subsistema. El tag lo define upstream (pkg/yqlib/no_lua.go).
GO_TAGS := yq_nolua
INSTDIR := $(HOME)/.local/bin

.PHONY: build
build: ## Compila todos los binarios en _build/
	@mkdir -p $(BINDIR)
	@for b in $(BINARIES); do \
		go build -tags '$(GO_TAGS)' -o $(BINDIR)/$$b ./cmd/$$b || exit 1; \
		printf '  %-10s ok\n' $$b; \
	done

.PHONY: test
test: ## Tests unitarios + de integración con cgroupfs
	@# -p 1: varios tests lanzan `go build` anidados; en paralelo compiten
	@# por el cache de Go y pueden quedarse esperando minutos.
	@go test -tags '$(GO_TAGS)' -p 1 ./... -count=1

.PHONY: test-gg
test-gg: ## Prueba end-to-end de ggroups contra cgroupfs real
	@./scripts/gg_test.sh

.PHONY: vet
vet: ## go vet
	@go vet -tags '$(GO_TAGS)' ./...

.PHONY: fmt
fmt: ## gofmt de todo el árbol
	@gofmt -w cmd pkg

.PHONY: check
check: fmt vet test ## Todo junto antes de commitear

.PHONY: install
install: build ## Instala binarios y symlinks de grimoire en ~/.local/bin
	@mkdir -p $(INSTDIR)
	@# rm -f: si el destino es un symlink viejo, `install`/`go install`
	@# escribirían a través de él y pisarían el archivo apuntado.
	@for b in $(BINARIES); do rm -f $(INSTDIR)/$$b; install -m 755 $(BINDIR)/$$b $(INSTDIR)/$$b; done
	@rm -f $(INSTDIR)/gg; install -m 755 scripts/gg $(INSTDIR)/gg
	@# Todos los applets son symlinks a grimoire, incluido yq (embedded).
	@# shoutrrr no se instala: es el middleware interno de raven.
	@for a in $$($(BINDIR)/grimoire --list); do \
		ln -sf grimoire $(INSTDIR)/$$a; \
	done
	@$(MAKE) --no-print-directory smoke-install
	@echo "Instalado en $(INSTDIR)"

.PHONY: smoke-install
smoke-install: ## Verifica los binarios ya instalados en INSTDIR
	@set -e; \
	[ -x $(INSTDIR)/grimoire ] || { echo "falta $(INSTDIR)/grimoire"; exit 1; }; \
	[ ! -L $(INSTDIR)/grimoire ] || { echo "$(INSTDIR)/grimoire es un symlink"; exit 1; }; \
	[ -L $(INSTDIR)/yq ] || { echo "$(INSTDIR)/yq no es el symlink al applet"; exit 1; }; \
	$(INSTDIR)/grimoire --list >/dev/null; \
	[ "$$($(INSTDIR)/grimoire awk 'BEGIN { printf "ok" }')" = "ok" ]; \
	echo hola | $(INSTDIR)/grimoire cat | grep -qx hola; \
	[ "$$(printf 'a: 1\n' | $(INSTDIR)/grimoire yq '.a')" = "1" ]; \
	$(INSTDIR)/yq --version | grep -q 'version'; \
	echo "  smoke install ok"

.PHONY: sizes
sizes: build ## Tamaño de cada binario
	@for b in $(BINARIES); do \
		printf '%-10s %8s\n' $$b "$$(stat -c%s $(BINDIR)/$$b | numfmt --to=iec 2>/dev/null || stat -c%s $(BINDIR)/$$b)"; \
	done

.PHONY: clean
clean: ## Borra artefactos
	@rm -rf $(BINDIR)
