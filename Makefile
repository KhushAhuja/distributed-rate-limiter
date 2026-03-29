.PHONY: build run test tidy lint docker-up docker-down clean

BINARY = rate-limiter
CMD    = ./cmd/server

build:
	go build -ldflags="-w -s" -o $(BINARY) $(CMD)

run:
	go run $(CMD)

test:
	go test ./... -v -race -count=1

tidy:
	go mod tidy

lint:
	golangci-lint run ./...

docker-up:
	docker compose -f deployments/docker-compose.yml up --build -d

docker-down:
	docker compose -f deployments/docker-compose.yml down -v

logs:
	docker compose -f deployments/docker-compose.yml logs -f rate-limiter

clean:
	rm -f $(BINARY)
	go clean -testcache
