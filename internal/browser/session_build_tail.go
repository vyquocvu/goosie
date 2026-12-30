package browser

func SelectDocumentText(appendXMLTree, wrapTextual bool, text string, wrap func(string) string) string {
	if appendXMLTree {
		return ""
	}
	if wrapTextual {
		return wrap(text)
	}
	return text
}

func ExecuteBuildSession(build func() (any, error), afterBuild func(sess any)) (any, error) {
	sess, err := build()
	if err != nil {
		return nil, err
	}
	if afterBuild != nil {
		afterBuild(sess)
	}
	return sess, nil
}

type SessionBuildTailDeps struct {
	StatusCode         int
	MarkCompleted      func()
	ReportRefused      func()
	ReportScriptErrors func()
}

func ExecuteSessionBuildTail(deps SessionBuildTailDeps) {
	deps.MarkCompleted()
	if deps.StatusCode >= 400 {
		deps.ReportRefused()
	}
	deps.ReportScriptErrors()
}
