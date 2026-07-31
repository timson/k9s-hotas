GO ?= go
VERSION ?= 0.1.0-dev
# The selected Go executable should resolve its own installation root.
GO_CMD = env -u GOROOT $(GO)

.PHONY: build test race vet check

build:
	mkdir -p bin
	$(GO_CMD) build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/k9s-hotas ./cmd/k9s-hotas

test:
	$(GO_CMD) test ./...

race:
	$(GO_CMD) test -race ./...

vet:
	$(GO_CMD) vet ./...

check: test vet build
