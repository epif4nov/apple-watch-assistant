.PHONY: deps run test build vet docker-up docker-down
deps:
	go mod tidy
run: deps
	go run ./cmd/server
test: deps
	go test ./...
build: deps
	go build ./cmd/server
vet: deps
	go vet ./...
docker-up:
	docker compose up -d --build
docker-down:
	docker compose down
