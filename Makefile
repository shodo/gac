.PHONY: check fmt vet test image service-test check-branch-name

COMPOSE := docker compose -f service-tests/compose.yaml
IMAGE := gac:service-test
GO_VERSION := $(shell go mod edit -json | sed -n 's/^[[:space:]]*"Go": "\(.*\)",*/\1/p')
# Removes the gac containers left by the service tests (they carry this label).
REMOVE_TEST_CONTAINERS := docker ps -aq --filter label=gac-service-test=true | xargs docker rm -f >/dev/null 2>&1 || true

## check: run every check the factory agents rely on (formatting, vet, tests)
check: fmt vet test

## fmt: fail if any Go file is not gofmt-formatted
fmt:
	@out="$$(gofmt -l .)"; \
	if [ -n "$$out" ]; then \
		echo "These files are not gofmt-formatted:"; echo "$$out"; exit 1; \
	fi

vet:
	go vet ./...

test:
	go test ./...

## image: build the gac Docker image used by the service tests
image:
	docker build --build-arg GO_VERSION=$(GO_VERSION) -t $(IMAGE) .

## service-test: run the service tests against the gac image and PostgreSQL (needs Docker with Compose)
service-test: image
	@$(REMOVE_TEST_CONTAINERS)
	$(COMPOSE) up -d --wait
	@status=0; \
	GAC_SERVICE_TEST_IMAGE=$(IMAGE) go test -tags servicetest -count=1 ./service-tests/... || status=$$?; \
	$(REMOVE_TEST_CONTAINERS); \
	$(COMPOSE) down -v; \
	exit $$status

## check-branch-name: fail if this branch touches openspec/changes/ and is not named change/<name>
## (compares with origin/main: run `git fetch` first)
check-branch-name:
	scripts/check-branch-name.sh "$$(git branch --show-current)" origin/main
