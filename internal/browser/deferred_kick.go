package browser

type DeferredKickDeps struct {
	CanKick  func() bool
	Claim    func() bool
	Snapshot func()
	AddWG    func()
	Done     func()
	Release  func()
	Launch   func(work func())
	Load     func(report func(loaded int))
	Report   func(loaded int)
}

func ExecuteKickDeferredImages(deps DeferredKickDeps) {
	if deps.CanKick == nil || !deps.CanKick() {
		return
	}
	if deps.Claim == nil || !deps.Claim() {
		return
	}
	if deps.Snapshot != nil {
		deps.Snapshot()
	}
	if deps.AddWG != nil {
		deps.AddWG()
	}
	launch := deps.Launch
	if launch == nil {
		launch = func(work func()) { go work() }
	}
	launch(func() {
		defer deps.Done()
		defer deps.Release()
		deps.Load(func(loaded int) {
			if loaded == 0 {
				return
			}
			deps.Report(loaded)
		})
	})
}
