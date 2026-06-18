VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test snapshot clean

## build: compile the generator into ./dist (pass VERSION=v0.0.1 to stamp)
build:
	cd create-car-reservations-mock-db && go build -trimpath -ldflags="$(LDFLAGS)" -o ../dist/create-car-reservations-mock-db .

## test: run tests
test:
	cd create-car-reservations-mock-db && go test ./...

## snapshot: build the full release matrix locally without publishing (needs goreleaser)
snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf dist
