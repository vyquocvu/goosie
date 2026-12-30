package browser

import "github.com/vyquocvu/goosie/internal/frame"

func PacedDamageChanged(damageEmpty bool, bgChanged bool) bool {
	return !damageEmpty || bgChanged
}

type RepaintPacedTailDeps struct {
	CanReuse         bool
	BgChanged        bool
	ComputeDamage    func() (frame.Rect, bool)
	UpdateLayer      func(damage frame.Rect)
	SetPacedBG       func()
	PublishPlanReuse func()
	CreateLayer      func() *frame.Layer
	SetLayerAndBG    func(layer *frame.Layer)
	PublishPlanNew   func(layer *frame.Layer)
}

func ExecuteRepaintPacedTail(deps RepaintPacedTailDeps) bool {
	if deps.CanReuse {
		damage, changed := deps.ComputeDamage()
		if !changed {
			return false
		}
		deps.UpdateLayer(damage)
		if deps.BgChanged {
			deps.SetPacedBG()
			deps.PublishPlanReuse()
		}
		return true
	}
	layer := deps.CreateLayer()
	deps.SetLayerAndBG(layer)
	deps.PublishPlanNew(layer)
	return true
}

func ContainsTab[T comparable](pending []T, tab T) bool {
	for _, t := range pending {
		if t == tab {
			return true
		}
	}
	return false
}

func DrainInspectRepaints[T any](pending []T, isCurrent func(T) bool, repaint func(T)) {
	for _, tab := range pending {
		if !isCurrent(tab) {
			continue
		}
		repaint(tab)
	}
}
