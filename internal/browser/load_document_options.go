package browser

type LoadDocumentOptionsDeps struct {
	SetMediaBackend     func()
	NewClipboard        func() any
	SetClipboard        func(any)
	AskDownloadLocation func() bool
	SetWindow           func()
	RequestCount        int
	SetRequest          func()
	SeedURLCount        int
	SeedWindowHandle    string
	SetSeed             func()
}

func ExecuteLoadDocumentOptions(deps LoadDocumentOptionsDeps) {
	deps.SetMediaBackend()
	if clipboard := deps.NewClipboard(); clipboard != nil {
		deps.SetClipboard(clipboard)
	}
	if deps.AskDownloadLocation() {
		deps.SetWindow()
	}
	if deps.RequestCount > 0 {
		deps.SetRequest()
	}
	if HasLoadSeed(deps.SeedURLCount, deps.SeedWindowHandle) {
		deps.SetSeed()
	}
}
