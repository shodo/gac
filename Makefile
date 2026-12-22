.PHONY: check fmt vet lint test image service-test check-branch-name

COMPOSE := docker compose -f service-tests/compose.yaml
IMAGE := gac:service-test
GO_VERSION := $(shell go mod edit -json | sed -n 's/^[[:space:]]*"Go": "\(.*\)",*/\1/p')
# golangci-lint, pinned. `go run` builds it once into the Go cache and does not touch go.mod.
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
# Removes the gac containers left by the service tests (they carry this label).
REMOVE_TEST_CONTAINERS := docker ps -aq --filter label=gac-service-test=true | xargs docker rm -f >/dev/null 2>&1 || true

## check: run every check the factory agents rely on (formatting, vet, lint, tests)
check: fmt vet lint test

## fmt: fail if any Go file is not gofmt-formatted
fmt:
	@out="$$(gofmt -l .)"; \
	if [ -n "$$out" ]; then \
		echo "These files are not gofmt-formatted:"; echo "$$out"; exit 1; \
	fi

vet:
	go vet ./...

## lint: run golangci-lint with .golangci.yml (magic numbers, unchecked errors, SQL built from strings, ...)
# GOWORK adds the module of gac's own lint rules (.golangci/ruleguard) for this run only.
lint:
	GOWORK=$(CURDIR)/.golangci/lint.work $(GOLANGCI_LINT) run ./...

test:
	go test ./...

## image: build the gac Docker image used by the service tests
image:
	docker build --build-arg GO_VERSION=$(GO_VERSION) -t $(IMAGE) .

## service-test: run the service tests against the gac image and PostgreSQL, and the adapter tests
## against the same PostgreSQL (needs Docker with Compose)
service-test: image
	@$(REMOVE_TEST_CONTAINERS)
	$(COMPOSE) up -d --wait
	@status=0; \
	GAC_SERVICE_TEST_IMAGE=$(IMAGE) go test -tags servicetest -count=1 ./service-tests/... ./internal/authz/infra/postgres/... || status=$$?; \
	$(REMOVE_TEST_CONTAINERS); \
	$(COMPOSE) down -v; \
	exit $$status

## check-branch-name: fail if this branch touches openspec/changes/ and is not named change/<name>
## (compares with origin/main: run `git fetch` first)
check-branch-name:
	scripts/check-branch-name.sh "$$(git branch --show-current)" origin/main
