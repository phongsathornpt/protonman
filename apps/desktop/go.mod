module github.com/phongsathornpt/protonman/apps/desktop

go 1.27.3

require (
	github.com/creack/pty v1.1.24
	github.com/egoist/mygo v1.0.0-beta.18
	github.com/phongsathornpt/protonman/packages/shared v0.0.0
	golang.org/x/crypto v0.59.0
	golang.org/x/image v0.46.0
)

require (
	github.com/cloudflare/circl v1.6.3 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/phongsathornpt/protonman/packages/shared => ../../packages/shared
