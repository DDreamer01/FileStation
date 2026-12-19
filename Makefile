.PHONY: web build test release clean

web:
	cd web && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/filestation ./cmd/filestation

test:
	go test -race -v ./...

release: web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/filestation-linux-amd64 ./cmd/filestation
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/filestation-linux-arm64 ./cmd/filestation

clean:
	rm -rf dist internal/webui/dist
