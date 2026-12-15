VERSION ?= dev
PREFIX ?= $(HOME)/.local
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test test-cf test-site test-security tf-validate test-all gen-docs check-docs build build-all install fmt vet tidy clean

test:
	go test -v -race ./...

test-security:
	go test -count=1 -v -race ./tests/security/...

test-cf:
	cd cloudflare-ingress && npm run typecheck && npm test

test-site:
	cmp -s scripts/install.sh site/public/install.sh
	cd site && npm run typecheck && npm run build

tf-validate:
	terraform fmt -check -recursive infra/terraform
	cd infra/terraform/modules/osf-linux-vm && terraform init -backend=false >/dev/null && terraform validate && rm -rf .terraform .terraform.lock.hcl
	cd infra/terraform/modules/osf-headscale && terraform init -backend=false >/dev/null && terraform validate && rm -rf .terraform .terraform.lock.hcl

test-all: vet test test-cf test-site tf-validate

gen-docs:
	go run ./cmd/osf-docgen
	go run ./cmd/osf compile template --out cloudflare-ingress/src/manifest.json

check-docs:
	go run ./cmd/osf-docgen --check

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal tests assets.go

tidy:
	go mod tidy

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf ./cmd/osf
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf-run ./cmd/osf-run

build-all:
	@mkdir -p bin
	@for target in "darwin arm64" "darwin amd64" "linux arm64" "linux amd64"; do \
		set -- $$target; \
		GOOS=$$1 GOARCH=$$2 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf-$$1-$$2 ./cmd/osf; \
		GOOS=$$1 GOARCH=$$2 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf-run-$$1-$$2 ./cmd/osf-run; \
	done
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf ./cmd/osf
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/osf-run ./cmd/osf-run

install: build
	install -d "$(PREFIX)/bin"
	install -m 0755 bin/osf "$(PREFIX)/bin/osf"
	install -m 0755 bin/osf-run "$(PREFIX)/bin/osf-run"

clean:
	rm -rf bin dist
