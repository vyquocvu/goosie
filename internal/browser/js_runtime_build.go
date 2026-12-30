package browser

type JSRuntimeBuildDeps struct {
	Enabled     bool
	Create      func() (any, error)
	HasContexts bool
	AttachSinks func(rt any)
	ReportError func(err error)
}

func ExecuteJSRuntimeBuild(deps JSRuntimeBuildDeps) any {
	if !deps.Enabled {
		return nil
	}
	rt, err := deps.Create()
	if deps.HasContexts {
		deps.AttachSinks(rt)
	}
	if err != nil {
		deps.ReportError(err)
		return nil
	}
	return rt
}
