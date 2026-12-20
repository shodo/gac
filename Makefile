.PHONY: check fmt vet test service-test

COMPOSE := docker compose -f service-tests/compose.yaml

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

## service-test: run the service tests against PostgreSQL in Docker (needs Docker with Compose)
service-test:
	$(COMPOSE) up -d --wait
	@status=0; \
	go test -tags servicetest -count=1 ./service-tests/... || status=$$?; \
	$(COMPOSE) down -v; \
	exit $$status
