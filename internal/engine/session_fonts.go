package engine

import (
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

type fontLoadState struct {
	fontBase  string
	fontFetch FontFetcher
	fontReg   FontRegistry

	deferFonts   bool
	pendingFonts []fontJob

	customFonts     *style.CustomFonts
	jsFontFaces     []fontFaceReg
	cssFontFaces    []fontFaceReg
	localFontFaces  []fontFaceReg
	localFontsReady bool
	loadedFontJobs  map[string]bool
	fontsCollected  bool
	fontDoc         *dom.Document
}
