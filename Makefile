.PHONY: frontend-build install build test dev-backend dev-frontend clean

frontend-build:
	cd web && npm install && npm run build && touch dist/.gitkeep

install: frontend-build
	go install ./cmd/redpen

build: frontend-build
	go build -o bin/redpen ./cmd/redpen

test:
	go test -race ./...
	cd web && npm run type-check

dev-backend:
	go run ./cmd/redpen serve

dev-frontend:
	cd web && npm run dev

clean:
	rm -rf bin/
