package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func hitBoxContains(obj *layout.Object, tx, ty float32) bool {
	x0, y0, x1, y1 := obj.BorderRect()
	if obj.Style == nil {
		return tx >= x0 && tx < x1 && ty >= y0 && ty < y1
	}
	return obj.Style.UsedBorderRadius(x1-x0, y1-y0, 1).Contains(x0, y0, x1, y1, tx, ty)
}

func (s *Session) HitTestLink(x, y float32) string {
	if s.Arena == nil {
		return ""
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if cur.Node != nil && cur.Node.DataAtom == dom.AtomA {
				if href := cur.Node.GetAttribute("href"); href != "" {
					return href
				}
			}
		}
	}
	return ""
}

type LinkInfo struct {
	Href   string
	Target string
	Rel    string
}

func (s *Session) HitTestLinkInfo(x, y float32) LinkInfo {
	if s.Arena == nil {
		return LinkInfo{}
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if cur.Node == nil || cur.Node.DataAtom != dom.AtomA {
				continue
			}
			href := cur.Node.GetAttribute("href")
			if href == "" {
				continue
			}
			info := LinkInfo{
				Href:   href,
				Target: strings.TrimSpace(cur.Node.GetAttribute("target")),
				Rel:    cur.Node.GetAttribute("rel"),
			}
			if info.Target == "" && cur.Node.Doc != nil {
				cur.Node.Doc.Node.Walk(func(candidate *dom.Node) bool {
					if candidate.Element() && candidate.Namespace == dom.NSHTML && candidate.Data == "base" && candidate.HasAttribute("target") {
						info.Target = strings.TrimSpace(candidate.GetAttribute("target"))
						return false
					}
					return true
				})
			}
			return info
		}
	}
	return LinkInfo{}
}

func (s *Session) HitTestImage(x, y float32) string {
	if s.Arena == nil {
		return ""
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		if obj.Node != nil && obj.Node.DataAtom == dom.AtomImg {
			if src := resolveImgSource(obj.Node, s.viewportW, float32(s.dpr)).Src; src != "" {
				return src
			}
		}
	}
	return ""
}

func resolveImgSource(n *dom.Node, viewportW, dpr float32) style.ImageSource {
	return selectedImageSource(n, viewportW, dpr)
}

func (s *Session) updateImgSourceSizes() {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	s.updateImgSourceSizesLocked()
}

func (s *Session) updateImgSourceSizesLocked() {
	if s.Doc == nil || s.natural == nil || s.decodedNatural == nil || s.sourceNatural == nil {
		return
	}
	clear(s.sourceNatural)
	_ = walkDocumentNoStats(s.Doc, &s.cssomWalkScratch, func(n *dom.Node) error {
		if n.Element() && (n.Data == "img" || dom.IsImageInput(n)) {
			candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
			if candidate.W > 0 && candidate.H > 0 {
				s.sourceNatural[n.ID] = layout.NaturalSize{W: candidate.W, H: candidate.H, FromSource: true}
			}
			s.syncNaturalSizeLocked(n.ID)
		}
		return nil
	})
}

func (s *Session) syncNaturalSizeLocked(id dom.NodeID) {
	if s.natural == nil {
		return
	}
	if size, ok := s.sourceNatural[id]; ok {
		s.natural[id] = size
		return
	}
	if size, ok := s.decodedNatural[id]; ok {
		s.natural[id] = size
		return
	}
	delete(s.natural, id)
}
