BINARY := chainlink
SRC    := src
BIN    := bin
# Release builds pass VERSION=<tag>; other builds get `git describe` output,
# which the update check treats as a development build.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# The Lune release self-install downloads: GitHub's latest when this is built.
# Pass LUNE_VERSION=<version> to pin another; if GitHub can't be reached the
# version in src/lune.go is kept. Looked up once, and only by builds.
LUNE_VERSION ?= $(eval LUNE_VERSION := $(shell curl -fsSL --max-time 10 \
	https://api.github.com/repos/lune-org/lune/releases/latest 2>/dev/null \
	| sed -n 's/^ *"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n1))$(LUNE_VERSION)
# The SHA-256 of that Lune release's assets, as "name=hex,name=hex". The
# release workflow passes the digests GitHub reports, and self-install then
# refuses a Lune download that differs. Empty leaves that check out.
LUNE_DIGESTS ?=
LDFLAGS = -s -w -X main.chainlinkVersion=$(VERSION) $(if $(LUNE_VERSION),-X main.bundledLuneVersion=$(LUNE_VERSION)) \
	$(if $(LUNE_DIGESTS),-X main.bundledLuneDigests=$(LUNE_DIGESTS))
# -trimpath keeps this machine's paths out of the binary, so the same source,
# Go version, VERSION and LUNE_* give the same bytes wherever it is built.
GOFLAGS_BUILD := -trimpath

# os-arch pairs built by `make build`
PLATFORMS := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64

TARGETS := $(foreach p,$(PLATFORMS),$(BIN)/$(BINARY)-$(p)$(if $(findstring windows,$(p)),.exe))

.PHONY: all build local test clean sums windows macos linux $(PLATFORMS)

# Run the tests once, then build every platform.
all: test build

build: $(TARGETS)

windows: windows-amd64 windows-arm64
macos: darwin-amd64 darwin-arm64
linux: linux-amd64 linux-arm64

# Each platform target runs the tests first.
$(PLATFORMS): %: test
	@$(MAKE) --no-print-directory $(BIN)/$(BINARY)-$*$(if $(findstring windows,$*),.exe)

$(BIN)/$(BINARY)-%:
	@mkdir -p $(BIN)
	cd $(SRC) && GOOS=$(word 1,$(subst -, ,$(basename $*))) GOARCH=$(word 2,$(subst -, ,$(basename $*))) \
		CGO_ENABLED=0 go build $(GOFLAGS_BUILD) -ldflags "$(LDFLAGS)" -o ../$@ .

# SHA256SUMS for the binaries in bin/, which the release publishes next to
# them and `chainlink update` checks its download against.
sums:
	cd $(BIN) && (sha256sum $(BINARY)-* 2>/dev/null || shasum -a 256 $(BINARY)-*) > SHA256SUMS

# Build for the current platform and install it to ~/.chainlink/bin.
LOCAL_DIR := $(HOME)/.chainlink/bin
GOHOSTOS  := $(shell go env GOHOSTOS)
EXE       := $(if $(filter windows,$(GOHOSTOS)),.exe)

# The binary is copied next to the old one and renamed over it, so it is a new
# file: macOS kills a signed binary that was overwritten in place (exit 137).
local: test
	@mkdir -p $(BIN) $(LOCAL_DIR)
	cd $(SRC) && CGO_ENABLED=0 go build $(GOFLAGS_BUILD) -ldflags "$(LDFLAGS)" -o ../$(BIN)/$(BINARY)$(EXE) .
	cp $(BIN)/$(BINARY)$(EXE) $(LOCAL_DIR)/.$(BINARY)$(EXE).new
	mv -f $(LOCAL_DIR)/.$(BINARY)$(EXE).new $(LOCAL_DIR)/$(BINARY)$(EXE)
	@echo "Installed $(LOCAL_DIR)/$(BINARY)$(EXE)"

test:
	cd $(SRC) && go test ./...

clean:
	rm -rf $(BIN)
