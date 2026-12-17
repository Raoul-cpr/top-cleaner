# One binary for every Mac, Intel and Apple Silicon.
universal:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/arm64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/amd64 .
	lipo -create -output dist/top-cleaner dist/arm64 dist/amd64
	codesign --force --sign - dist/top-cleaner
	rm dist/arm64 dist/amd64

.PHONY: universal
