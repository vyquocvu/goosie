package style

func GeneratedInlineStyle(parent *ComputedStyle) *ComputedStyle {
	cs := DefaultStyle()
	inheritFromParent(&cs, parent)
	cs.Display = DisplayInline
	return &cs
}
