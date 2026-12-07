.PHONY: build test test-keychain app install clean
build:
	go build -o build/tokenward ./cmd/tokenward
test:
	go test ./...
# Round-trips a throwaway item through the REAL macOS keychain / Secret Service.
test-keychain:
	TOKENWARD_KEYCHAIN_IT=1 go test ./internal/keyring/ -run RealKeychain -v
app: build
	gui/build-app.sh build/tokenward
install:
	./install.sh
clean:
	rm -rf build bin
