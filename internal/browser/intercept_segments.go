package browser

import "time"

func ExecuteToolbarPointer(isPress bool, handle func(), focusIsAddress func() bool, imeOff func(), notify func()) {
	handle()
	if focusIsAddress != nil && focusIsAddress() {
		imeOff()
	}
	if isPress {
		notify()
	}
}

func ExecuteSuggestionPointer(isPressLeft, isMotion bool, hit func() (string, bool), click func(string), hover func()) bool {
	if isPressLeft {
		if url, ok := hit(); ok {
			click(url)
			return true
		}
	}
	if isMotion {
		hover()
		return true
	}
	return false
}

func ExecuteBookmarkPointer(inBar, isPressLeft, isMotion bool, hit func() (string, bool), click func(string), hover func()) bool {
	if !inBar {
		return false
	}
	if isPressLeft {
		if url, ok := hit(); ok {
			click(url)
			return true
		}
	}
	if isMotion {
		hover()
		return true
	}
	return true
}

func ExecuteAddressFocusForward(focusAddress, isPointerAction bool, handle func()) {
	if focusAddress && isPointerAction {
		handle()
	}
}

func ExecuteUnresponsiveGate(hasTimeout bool, install func() bool, clearLoading func(), markPrompt func()) bool {
	if !hasTimeout {
		return false
	}
	if install() {
		clearLoading()
		markPrompt()
		return true
	}
	return false
}

func ResizeContentSize(winW, contentDevH int32, scale int32) (int, int) {
	sc := int(scale)
	return int(winW) / sc, int(contentDevH) / sc
}

type ResizeHandlingDeps struct {
	SetPresentedSize func()
	SetToolbarBounds func()
	Notify           func()
	Resize           func()
	Enqueue          func()
}

func ExecuteResizeHandling(deps ResizeHandlingDeps) {
	deps.SetPresentedSize()
	deps.SetToolbarBounds()
	deps.Notify()
	deps.Resize()
	deps.Enqueue()
}

func PumpChromeEvents[T any](events <-chan T, tickConfig func() (time.Duration, func()), intercept func(T) bool, out chan<- T) {
	defer close(out)
	var tick <-chan time.Time
	var tickFn func()
	var ticker *time.Ticker
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for {
		if tickFn == nil {
			if interval, fn := tickConfig(); fn != nil && interval > 0 {
				ticker = time.NewTicker(interval)
				tick, tickFn = ticker.C, fn
			}
		}
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if intercept(ev) {
				continue
			}
			out <- ev
		case <-tick:
			tickFn()
		}
	}
}

func ExecuteSuggestionZone(visible func() bool, isPressLeft, isMotion bool, hit func() (string, bool), click func(string), hover func()) bool {
	if visible == nil || !visible() {
		return false
	}
	return ExecuteSuggestionPointer(isPressLeft, isMotion, hit, click, hover)
}

func ExecuteBookmarkZone(showBar bool, inBar func() bool, isPressLeft, isMotion bool, hit func() (string, bool), click func(string), hover func()) bool {
	if !showBar {
		return false
	}
	return ExecuteBookmarkPointer(inBar(), isPressLeft, isMotion, hit, click, hover)
}

func ExecuteToolbarZone(inZone, isPress bool, handle func(), focusIsAddress func() bool, imeOff func(), notify func()) bool {
	if !inZone {
		return false
	}
	ExecuteToolbarPointer(isPress, handle, focusIsAddress, imeOff, notify)
	return true
}

func ResolveTabDragging(isRelease bool, dragging func() bool) bool {
	if !isRelease {
		return false
	}
	return dragging()
}
