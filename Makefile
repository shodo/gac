.PHONY: check fmt vet test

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
