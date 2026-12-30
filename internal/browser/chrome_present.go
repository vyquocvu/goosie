package browser

import "github.com/vyquocvu/goosie/internal/frame"

type ChromeCompositionDeps struct {
	FillWhiteBitmap  func() *frame.Bitmap
	ChromeH          int32
	DrawTabBar       func(stripOff int32)
	StripOff         int32
	DrawToolbar      func()
	ShowBookmarksBar bool
	DrawBookmarks    func()
}

func ExecuteChromeComposition(deps ChromeCompositionDeps) {
	if bmp := deps.FillWhiteBitmap(); bmp != nil {
		bmp.FillRect(frame.Rect4(0, 0, int32(bmp.W), deps.ChromeH), frame.RGB(255, 255, 255), nil)
	}
	deps.DrawTabBar(deps.StripOff)
	deps.DrawToolbar()
	if deps.ShowBookmarksBar {
		deps.DrawBookmarks()
	}
}

func LaunchNavAssets(manifestURL, faviconURL string, launchManifest func(), launchFavicon func()) {
	if manifestURL != "" {
		launchManifest()
	}
	if faviconURL != "" {
		launchFavicon()
	}
}

type PresentChromeSetupDeps struct {
	EnsureChromeBitmap func()
	ComposeChrome      func()
	EnsureOutBitmap    func()
	SetPresentedSize   func()
}

func ExecutePresentChromeSetup(deps PresentChromeSetupDeps) {
	deps.EnsureChromeBitmap()
	deps.ComposeChrome()
	deps.EnsureOutBitmap()
	deps.SetPresentedSize()
}
