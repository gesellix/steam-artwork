.PHONY: build test

# Builds the tool for this machine, and next to it the one for the Steam Deck,
# which "pack" puts into the packages.
build:
	CGO_ENABLED=0 go build -trimpath -o bin/steam-artwork .
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/steam-artwork-linux-amd64 .

test:
	go vet ./...
	go test ./...
