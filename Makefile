APP          := forker
PKG          := ./cmd/forker
BUILD_DIR    := dist
BASE_VERSION := 0.1.0
GIT_TAG      := $(shell git describe --tags --exact-match 2>/dev/null)
GIT_SHA      := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
GIT_DIRTY    := $(shell test -n "$$(git status --porcelain 2>/dev/null)" && echo -dirty)
VERSION      := $(if $(GIT_TAG),$(GIT_TAG),$(BASE_VERSION)+$(GIT_SHA)$(GIT_DIRTY))
LDFLAGS      := -s -w -X forker/internal/cli.Version=$(VERSION)

# Prefer ~/.local/bin so the binary persists across Go toolchain upgrades (e.g. mise/asdf).
INSTALL_DIR  ?= $(HOME)/.local/bin
INSTALL_PATH := $(INSTALL_DIR)/$(APP)

.DEFAULT_GOAL := install
.PHONY: all install update build vet test check uninstall clean help

all: install

build:
	@mkdir -p "$(BUILD_DIR)"
	go build -trimpath -ldflags "$(LDFLAGS)" -o "$(BUILD_DIR)/$(APP)" $(PKG)
	@echo "Built $(BUILD_DIR)/$(APP) ($(VERSION))"

install: build
	@mkdir -p "$(INSTALL_DIR)"
	@tmp="$(INSTALL_DIR)/.$(APP).tmp.$$$$"; \
		cp "$(BUILD_DIR)/$(APP)" "$$tmp" && \
		chmod 755 "$$tmp" && \
		mv -f "$$tmp" "$(INSTALL_PATH)"
	@echo "Installed $(INSTALL_PATH) ($(VERSION))"
	@case ":$$PATH:" in \
		*":$(INSTALL_DIR):"*) ;; \
		*) echo "Warning: $(INSTALL_DIR) is not in your PATH. Add: export PATH=\"$(INSTALL_DIR):\$$PATH\"" ;; \
	esac
	@"$(INSTALL_PATH)" version

update:
	@if git rev-parse --abbrev-ref --symbolic-full-name @{u} >/dev/null 2>&1; then \
		echo "Pulling latest changes..."; \
		git pull --ff-only; \
	else \
		echo "No upstream tracking branch configured; rebuilding from local source."; \
	fi
	@$(MAKE) --no-print-directory install

vet:
	go vet ./...

test:
	go test ./...

check: vet test

uninstall:
	@if [ -f "$(INSTALL_PATH)" ]; then \
		rm -f "$(INSTALL_PATH)"; \
		echo "Removed $(INSTALL_PATH)"; \
	else \
		echo "$(INSTALL_PATH) not found"; \
	fi

clean:
	rm -rf "$(BUILD_DIR)"

help:
	@echo "Targets:"
	@echo "  make              Build and install $(APP) into $(INSTALL_DIR) (default)"
	@echo "  make install      Same as make; atomically replaces existing binary"
	@echo "  make update       Pull latest changes (if remote tracked) and reinstall"
	@echo "  make build        Build $(BUILD_DIR)/$(APP) without installing"
	@echo "  make check        Run go vet and go test"
	@echo "  make uninstall    Remove $(INSTALL_PATH)"
	@echo "  make clean        Remove $(BUILD_DIR)/"
	@echo ""
	@echo "Override install dir: make INSTALL_DIR=/usr/local/bin install"
