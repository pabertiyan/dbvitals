VERSION ?= 0.1.0
BINARY := dbvitals
DIST_DIR ?= dist
GOBIN ?= $(shell go env GOBIN)
ifeq ($(strip $(GOBIN)),)
GOBIN := $(shell go env GOPATH)/bin
endif
LDFLAGS := -s -w -X github.com/pabertiyan/dbvitals/internal/report.ToolVersion=$(VERSION)
TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

.PHONY: build install release clean

build:
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/dblens

install:
	mkdir -p "$(GOBIN)"
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" -o "$(GOBIN)/$(BINARY)" ./cmd/dblens

release:
	mkdir -p $(DIST_DIR)
	@set -e; for target in $(TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; ext=; \
		if [ "$$os" = windows ]; then ext=.exe; fi; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" -o "$(DIST_DIR)/$(BINARY)_$(VERSION)_$${os}_$${arch}$${ext}" ./cmd/dblens; \
	done

clean:
	rm -rf $(DIST_DIR) $(BINARY)
