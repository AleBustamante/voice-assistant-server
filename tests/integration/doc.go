// Package integration contains end-to-end tests that run the full server
// binary against a real Home Assistant instance in Docker and real recorded
// audio fixtures. The tests are guarded by the "integration" build tag so the
// default `go test ./...` does not run them. See
// docs/dev/how-to/run-integration-test.md.
package integration
