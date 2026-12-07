.PHONY: build touchid test test-keychain app install clean
build:
	go build -o build/ocluso ./cmd/ocluso
# The helper for --touch-id keys; macOS only. It must sit next to the CLI.
touchid:
	touchid/build.sh build/ocluso-touch-id
test:
	go test ./...
# Round-trips a throwaway item through the REAL macOS keychain / Secret Service.
test-keychain:
	OCLUSO_KEYCHAIN_IT=1 go test ./internal/keyring/ -run RealKeychain -v
app: build
	gui/build-app.sh build/ocluso
install:
	./install.sh
clean:
	rm -rf build bin
