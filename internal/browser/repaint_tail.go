package browser

import "github.com/vyquocvu/goosie/internal/frame"

type RepaintTailDeps struct {
	CanReuse           bool
	IsActive           bool
	BgChanged          bool
	UpdateLayerActive  func()
	RepublishPlan      func()
	SetContentInactive func()
	CreateLayer        func() *frame.Layer
	SetLayer           func(layer *frame.Layer)
	PublishPlan        func(layer *frame.Layer)
	Publish            func()
}

func ExecuteRepaintTabTail(deps RepaintTailDeps) {
	if deps.CanReuse {
		if deps.IsActive {
			deps.UpdateLayerActive()
			if deps.BgChanged {
				deps.RepublishPlan()
			}
		} else {
			deps.SetContentInactive()
		}
		deps.Publish()
		return
	}
	layer := deps.CreateLayer()
	deps.SetLayer(layer)
	if deps.IsActive {
		deps.PublishPlan(layer)
	}
	deps.Publish()
}
