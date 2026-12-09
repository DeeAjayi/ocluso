.PHONY: build touchid test test-keychain app app-signed app-release app-publish install clean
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
# The app for other people's Macs, in two steps. The second sends it to Apple
# and needs the notary key, which AI agents can't use.
app-signed:
	gui/release-app.sh build
app-release: app-signed
	gui/release-app.sh notarize
# Then: the zip on the GitHub release and the cask in the tap.
app-publish:
	ocluso run -t GITHUB_TOKEN -- gui/publish-app.sh
install:
	./install.sh
clean:
	rm -rf build bin
