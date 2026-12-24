module github.com/phongsathornpt/protonman/apps/desktop

go 1.27

require (
	github.com/a-h/templ v0.3.1070
	github.com/creack/pty v1.1.24
	github.com/phongsathornpt/protonman/packages/shared v0.0.0
	github.com/wailsapp/wails/v3 v3.1.0
	github.com/yuin/goldmark v1.8.2
	golang.org/x/crypto v0.59.0
	golang.org/x/image v0.46.0
)

require (
	github.com/coder/websocket v1.8.14 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
)

replace github.com/phongsathornpt/protonman/packages/shared => ../../packages/shared
