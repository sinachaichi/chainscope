.PHONY: build test race lint up down

build:
	go build -trimpath -o bin/chainscope ./cmd/chainscope

# Store tests need TEST_DATABASE_URL. They clear that database.
test:
	go test ./...

race:
	go test -race ./...

lint:
	golangci-lint run

up:
	docker-compose up -d --build

down:
	docker-compose down
