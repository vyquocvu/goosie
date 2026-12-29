package style

func (s *ComputedStyle) BgGradient() Gradient {
	if s == nil || s.Rare == nil {
		return Gradient{}
	}
	return s.Rare.BackgroundGradient
}

func (s *ComputedStyle) BgRadialGradient() RadialGradient {
	if s == nil || s.Rare == nil {
		return RadialGradient{}
	}
	return s.Rare.BackgroundRadialGradient
}

func (s *ComputedStyle) BgGradientPtr() *Gradient {
	if s == nil || s.Rare == nil || s.Rare.BackgroundGradient.Empty() {
		return nil
	}
	return &s.Rare.BackgroundGradient
}

func (s *ComputedStyle) BgRadialGradientPtr() *RadialGradient {
	if s == nil || s.Rare == nil || s.Rare.BackgroundRadialGradient.Empty() {
		return nil
	}
	return &s.Rare.BackgroundRadialGradient
}

func (s *ComputedStyle) HasBgGradient() bool {
	return s != nil && s.Rare != nil && !s.Rare.BackgroundGradient.Empty()
}

func (s *ComputedStyle) HasBgRadialGradient() bool {
	return s != nil && s.Rare != nil && !s.Rare.BackgroundRadialGradient.Empty()
}

func (s *ComputedStyle) HasAnyBgGradient() bool {
	return s != nil && s.Rare != nil && (!s.Rare.BackgroundGradient.Empty() || !s.Rare.BackgroundRadialGradient.Empty())
}

func (s *ComputedStyle) ClearBgGradients() {
	if s == nil || s.Rare == nil {
		return
	}
	r := s.ensureRare()
	r.BackgroundGradient = Gradient{}
	r.BackgroundRadialGradient = RadialGradient{}
}

func (s *ComputedStyle) SetBgGradient(g Gradient) {
	if s == nil {
		return
	}
	if g.Empty() {
		if s.Rare != nil {
			s.ensureRare().BackgroundGradient = Gradient{}
		}
		return
	}
	s.ensureRare().BackgroundGradient = g
}

func (s *ComputedStyle) SetBgRadialGradient(rg RadialGradient) {
	if s == nil {
		return
	}
	if rg.Empty() {
		if s.Rare != nil {
			s.ensureRare().BackgroundRadialGradient = RadialGradient{}
		}
		return
	}
	s.ensureRare().BackgroundRadialGradient = rg
}

func (s *ComputedStyle) SetBgGradients(g Gradient, rg RadialGradient) {
	if s == nil {
		return
	}
	if g.Empty() && rg.Empty() {
		s.ClearBgGradients()
		return
	}
	r := s.ensureRare()
	r.BackgroundGradient = g
	r.BackgroundRadialGradient = rg
}
