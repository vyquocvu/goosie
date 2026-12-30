package browser

func ResizeReflowPlan(contentW, contentH int, preset *DevicePreset) (reflowW, reflowH float32, canHover, finePointer bool) {
	reflowW = float32(contentW)
	reflowH = float32(contentH)
	canHover, finePointer = true, true
	if preset != nil {
		reflowW = float32(preset.Width)
		reflowH = float32(preset.Height)
		canHover = !preset.Mobile
		finePointer = !preset.Mobile
	}
	return reflowW, reflowH, canHover, finePointer
}

type HandleResizeDeps struct {
	SetContentSize         func()
	HasScheduler           bool
	ResizeViewport         func()
	HasTabSession          func() bool
	Preset                 *DevicePreset
	ContentW               int
	ContentH               int
	SetViewportSize        func(w, h float32)
	Reflow                 func(w float32) error
	ReportReflowError      func(error)
	SetDevicePixelRatio    func()
	SetPointerCapabilities func(canHover, finePointer bool)
	FireResizeEvent        func()
	Repaint                func()
}

func ExecuteHandleResize(deps HandleResizeDeps) {
	deps.SetContentSize()
	if deps.HasScheduler {
		deps.ResizeViewport()
	}
	if !deps.HasTabSession() {
		return
	}
	reflowW, reflowH, canHover, finePointer := ResizeReflowPlan(deps.ContentW, deps.ContentH, deps.Preset)
	deps.SetViewportSize(reflowW, reflowH)
	if err := deps.Reflow(reflowW); err != nil {
		deps.ReportReflowError(err)
		return
	}
	deps.SetDevicePixelRatio()
	deps.SetPointerCapabilities(canHover, finePointer)
	deps.FireResizeEvent()
	deps.Repaint()
}
