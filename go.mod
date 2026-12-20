module github.com/vyquocvu/goosie

go 1.26.11

replace github.com/dop251/goja => ./third_party/goja

require (
	github.com/andybalholm/brotli v1.2.7
	github.com/dop251/goja v0.0.0-20260926152631-39ec2650adc9
	golang.org/x/image v0.45.0
	golang.org/x/net v0.62.0
	golang.org/x/text v0.43.0
)

require (
	github.com/dlclark/regexp2/v2 v2.5.2 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/sys v0.49.0 // indirect
)
