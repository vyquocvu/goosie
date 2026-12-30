package browser

type FormSubmissionDeps struct {
	ResolveTarget func() string
	NeedsContext  bool
	Name          string
	FindNamed     func() any
	SwitchTo      func(tab any)
	NewTab        func()
	ActiveTab     func() any
	CurrentTab    func() any
	SetCurrentTab func(tab any)
	SameTab       func(a, b any) bool
	SetName       func(tab any, name string)
	MethodKind    FormMethodKind
	Encoded       func() string
	Enctype       func() string
	NavigateGet   func(targetURL string)
	NavigatePost  func(targetURL, contentType string)
}

func ExecuteFormSubmission(deps FormSubmissionDeps) {
	targetURL := deps.ResolveTarget()
	if deps.NeedsContext {
		if existing := deps.FindNamed(); existing != nil {
			deps.SwitchTo(existing)
			deps.SetCurrentTab(existing)
		} else {
			deps.NewTab()
			next := deps.ActiveTab()
			if next == nil || deps.SameTab(next, deps.CurrentTab()) {
				return
			}
			deps.SetName(next, deps.Name)
			deps.SetCurrentTab(next)
		}
	}
	switch deps.MethodKind {
	case FormMethodGet:
		deps.NavigateGet(AppendFormQuery(targetURL, deps.Encoded()))
	case FormMethodPost:
		deps.NavigatePost(targetURL, FormContentType(deps.Enctype()))
	}
}
