.PHONY: build test race

build:
	go build -trimpath -o bin/chainscope ./cmd/chainscope

# Store tests need TEST_DATABASE_URL. They clear that database.
test:
	go test ./...

race:
	go test -race ./...
