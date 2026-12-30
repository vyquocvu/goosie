package browser

import "github.com/vyquocvu/goosie/internal/js"

type ResourceTiming struct {
	Runtime func() *js.Runtime
}

func (t ResourceTiming) Start() float64 {
	if t.Runtime == nil {
		return 0
	}
	rt := t.Runtime()
	if rt == nil {
		return 0
	}
	return rt.PerformanceNow()
}

func (t ResourceTiming) Done(initiator, resolvedURL string, startedAt float64, body []byte) {
	if t.Runtime == nil {
		return
	}
	rt := t.Runtime()
	if rt == nil {
		return
	}
	rt.RecordResourceTiming(initiator, resolvedURL, startedAt, len(body), true)
}
