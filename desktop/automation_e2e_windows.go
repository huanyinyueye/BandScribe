//go:build e2e

package main

// E2E builds (go build -tags e2e ./desktop) let mygo-automation drive the
// native panels and the review WebView when MYGO_AUTOMATION names a socket.
import _ "github.com/egoist/mygo/plugins/automation"
