package style

import (
	"reflect"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

const (
	stateHover            = css.InteractiveHover
	stateFocus            = css.InteractiveFocus
	stateFocusVisible     = css.InteractiveFocusVisible
	stateActive           = css.InteractiveActive
	statePlaceholderShown = uint8(1 << 4)
)

type InteractiveResolution struct {
	Nodes          []dom.NodeID
	PreviousStyles map[dom.NodeID]*ComputedStyle
	PreviousPseudo map[PseudoKey]*ComputedStyle
	Visited        int
}

func (r *Resolver) ResolveInteractiveStates(doc *dom.Document, vp Viewport, fonts *CustomFonts, styles map[dom.NodeID]*ComputedStyle, pseudos map[PseudoKey]*ComputedStyle) (InteractiveResolution, bool) {
	var out InteractiveResolution
	if r == nil || r.index == nil || doc == nil || styles == nil || pseudos == nil || !r.incrementalInteractiveSafe || !r.hasSnapshot || r.index.hasHas {
		return out, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.incrementalInteractiveSafe || !r.hasSnapshot || vp != r.snapshotViewport || r.lastDoc != doc {
		return out, false
	}
	if doc.Node.StyleDirty || doc.Node.ChildStyleDirty || doc.TreeSeq() != r.snapshotTreeSeq {
		return out, false
	}
	seq := css.InteractiveStateSeq()
	if seq == r.snapshotInteractiveSeq {
		return out, false
	}
	regProps := doc.RegisteredProperties()
	if (len(r.snapshotProperties) > 0 || len(regProps) > 0) && !reflect.DeepEqual(r.snapshotProperties, regProps) {
		return out, false
	}

	nowStates := css.SnapshotInteractiveStates(doc)
	changed := make(map[*dom.Node]uint8)
	for n, before := range r.snapshotStates {
		now := nowStates[n]
		if before != now {
			changed[n] = before ^ now
		}
	}
	for n, now := range nowStates {
		if _, seen := r.snapshotStates[n]; !seen && now != 0 {
			changed[n] = now
		}
	}
	if len(changed) == 0 {
		r.snapshotInteractiveSeq = seq
		return out, false
	}

	roots := make([]*dom.Node, 0, len(changed))
	for n, delta := range changed {
		if n == nil || !n.Element() {
			return out, false
		}
		matchedStateRule := false
		for _, candidate := range r.index.candidates(n) {
			if selectorUsesState(candidate.sel, delta) {
				matchedStateRule = true
				break
			}
		}
		if !matchedStateRule {
			continue
		}
		hasChangedAncestor := false
		for p := n.Parent; p != nil; p = p.Parent {
			if parentDelta, ok := changed[p]; ok {
				parentMatches := false
				for _, candidate := range r.index.candidates(p) {
					if selectorUsesState(candidate.sel, parentDelta) {
						parentMatches = true
						break
					}
				}
				if !parentMatches {
					continue
				}
				hasChangedAncestor = true
				break
			}
		}
		if !hasChangedAncestor {
			roots = append(roots, n)
		}
	}
	if len(roots) == 0 {
		r.snapshotStates = nowStates
		r.snapshotInteractiveSeq = seq
		r.snapshotViewport = vp
		doc.FullStyleDirty = false
		return out, true
	}

	affected := make(map[dom.NodeID]struct{})
	for _, root := range roots {
		collectStyleSubtree(root, affected)
	}
	out.Nodes = make([]dom.NodeID, 0, len(affected))
	out.PreviousStyles = make(map[dom.NodeID]*ComputedStyle, len(affected))
	out.PreviousPseudo = make(map[PseudoKey]*ComputedStyle)
	for id := range affected {
		out.Nodes = append(out.Nodes, id)
		out.PreviousStyles[id] = styles[id]
	}
	for key, cs := range pseudos {
		if _, ok := affected[key.NodeID]; ok {
			out.PreviousPseudo[key] = cs
		}
	}
	six := css.NewSiblingIndex()
	for _, root := range roots {
		resolveNode(root, r.index, slottedRulesFor(root), styles, vp, fonts, six)
	}
	reResolvePseudoSubtree(roots, r.index, styles, fonts, affected, pseudos)
	out.Visited = len(affected)
	r.snapshotStates = nowStates
	r.snapshotInteractiveSeq = seq
	r.snapshotViewport = vp
	doc.FullStyleDirty = false
	return out, true
}

func (r *Resolver) snapshotInteractiveState(doc *dom.Document, vp Viewport) {
	if r == nil || doc == nil {
		return
	}
	r.snapshotStates = css.SnapshotInteractiveStates(doc)
	r.snapshotInteractiveSeq = css.InteractiveStateSeq()
	r.snapshotTreeSeq = doc.TreeSeq()
	r.snapshotProperties = doc.RegisteredProperties()
	r.snapshotViewport = vp
	r.hasSnapshot = true
}

func collectStyleSubtree(root *dom.Node, ids map[dom.NodeID]struct{}) {
	if root == nil {
		return
	}
	ids[root.ID] = struct{}{}
	if root.ShadowRoot != nil {
		for c := root.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
			collectStyleSubtree(c, ids)
		}
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		collectStyleSubtree(c, ids)
	}
}

func interactiveSelectorSupport(selectors []css.Selector) (bool, uint8) {
	var mask uint8
	unsafe := false
	for _, selector := range selectors {
		usesState := false
		localMask := uint8(0)
		for _, part := range selector.Parts {
			for _, cond := range part.Conditions {
				if cond.Type != css.CondPseudoClass {
					continue
				}
				bit := interactiveStateBit(cond.Value)
				if bit != 0 {
					usesState = true
					localMask |= bit
					continue
				}
				if changesDuringInteraction(cond.Value) {
					unsafe = true
				}
				if isFunctionalPseudo(cond.Value) && strings.Contains(cond.Pseudo, ":") {
					if containsInteractiveState(cond.Pseudo) {
						usesState = true
					}
					unsafe = true
				}
			}
		}
		if !usesState {
			continue
		}
		mask |= localMask
		if len(selector.Parts) != 1 || localMask == 0 || localMask&statePlaceholderShown != 0 {
			unsafe = true
		}
	}
	return mask != 0 && !unsafe, mask
}

func interactiveStateBit(name string) uint8 {
	switch strings.ToLower(name) {
	case "hover":
		return stateHover
	case "focus":
		return stateFocus
	case "focus-visible":
		return stateFocusVisible
	case "active":
		return stateActive
	case "placeholder-shown":
		return statePlaceholderShown
	default:
		return 0
	}
}

func selectorUsesState(selector css.Selector, states uint8) bool {
	for _, part := range selector.Parts {
		for _, cond := range part.Conditions {
			if cond.Type == css.CondPseudoClass && interactiveStateBit(cond.Value)&states != 0 {
				return true
			}
		}
	}
	return false
}

func changesDuringInteraction(name string) bool {
	switch strings.ToLower(name) {
	case "focus-within", "checked", "placeholder-shown", "valid", "invalid", "user-valid", "user-invalid",
		"enabled", "disabled", "required", "optional", "in-range", "out-of-range", "read-only", "read-write",
		"default", "indeterminate", "target":
		return true
	default:
		return false
	}
}

func isFunctionalPseudo(name string) bool {
	switch strings.ToLower(name) {
	case "not", "is", "where", "has", "host", "host-context":
		return true
	default:
		return false
	}
}

func containsInteractiveState(arg string) bool {
	arg = strings.ToLower(arg)
	for _, name := range []string{":hover", ":focus", ":focus-visible", ":active"} {
		if strings.Contains(arg, name) {
			return true
		}
	}
	return false
}
