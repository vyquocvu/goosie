module github.com/vyquocvu/goosie

go 1.27

replace github.com/dop251/goja => ./third_party/ekumagoja

require (
	github.com/andybalholm/brotli v1.2.7
	github.com/dop251/goja v0.0.0-20260926152631-39ec2650adc9
	golang.org/x/image v0.45.0
	golang.org/x/net v0.62.0
	golang.org/x/text v0.43.0
)

require (
	github.com/hajimehoshi/ekuma v0.6.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
)

replace github.com/hajimehoshi/ekuma => ./third_party/ekuma
