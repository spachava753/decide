VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || echo v0.1.0)
LDFLAGS := -X github.com/spachava753/decide/internal/cli.Version=$(VERSION)

.PHONY: build install test vet fmt-check check clean

build:
	go build -ldflags "$(LDFLAGS)" -o decide .

install:
	go install -ldflags "$(LDFLAGS)" ./...

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

check: fmt-check vet test

clean:
	rm -f decide
