module dropo

go 1.27.4

require (
	dropocore v0.0.0
	github.com/energye/systray v1.0.3
	github.com/go-ole/go-ole v1.3.0
	github.com/metacubex/utls v1.8.8
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
)

replace dropocore => ./mobile/dropocore

require (
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.4 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/exp v0.0.0-20261128033645-f63ec7c7eed0 // indirect
	golang.org/x/text v0.44.0 // indirect
)
