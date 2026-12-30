package paint

import (
	"image"
	"math"
	"reflect"
	"slices"

	"github.com/vyquocvu/goosie/internal/frame"
)

type List struct {
	cmds         []DisplayCmd
	bounds       frame.Rect
	pending      []pendingGroup
	fixedSeqs    []pendingFixedRange
	hasFixedBG   bool
	fixedScale   float32
	fixedScrollX float32
	fixedScrollY float32
	zPath        string
	hasZ         bool
}

type pendingFixedRange struct {
	first, last int32
}

type Group struct {
	OwnOpacity float32
	Bounds     frame.Rect
	Start      int
	End        int
}

type pendingGroup struct {
	own         float32
	first, last int32
}

func NewList(n int) *List {
	if n < 0 {
		n = 0
	}
	return &List{cmds: make([]DisplayCmd, 0, n)}
}

func (l *List) Reset() {
	for i := range l.cmds {
		l.cmds[i] = DisplayCmd{}
	}
	l.cmds = l.cmds[:0]
	l.bounds = frame.Rect{}
	l.pending = l.pending[:0]
	l.fixedSeqs = l.fixedSeqs[:0]
	l.hasFixedBG = false
	l.fixedScale = 0
	l.fixedScrollX = 0
	l.fixedScrollY = 0
	l.hasZ = false
}

func (l *List) Append(c DisplayCmd) {
	n := len(l.cmds)
	c.Seq = int32(n)
	c.ZKey = l.zPath
	if c.Z != 0 || c.ZKey != "" {
		l.hasZ = true
	}
	if n < cap(l.cmds) {
		l.cmds = l.cmds[:n+1]
		l.cmds[n] = c
	} else {
		l.cmds = append(l.cmds, c)
	}
	if b, ok := c.Bounds(); ok {
		if n == 0 || l.bounds.Empty() {
			l.bounds = b
		} else {
			l.bounds = l.bounds.Union(b)
		}
	}
}

func (l *List) AddGroup(own float32, count int) {
	if count <= 0 || own <= 0 || own >= 1 {
		return
	}
	last := int32(len(l.cmds))
	l.pending = append(l.pending, pendingGroup{own: own, first: last - int32(count), last: last})
}

func (l *List) AddBlendGroup(count int) {
	if count <= 0 {
		return
	}
	last := int32(len(l.cmds))
	l.pending = append(l.pending, pendingGroup{own: 1, first: last - int32(count), last: last})
}

func (l *List) AddFixedRange(first, last int) {
	if last <= first {
		return
	}
	l.fixedSeqs = append(l.fixedSeqs, pendingFixedRange{first: int32(first), last: int32(last)})
}

func (l *List) SetFixedBG() { l.hasFixedBG = true }

func (l *List) SetRootScrollMeta(scale, scrollX, scrollY float32) {
	l.fixedScale = scale
	l.fixedScrollX = scrollX
	l.fixedScrollY = scrollY
}

func (l *List) Len() int { return len(l.cmds) }

func (l *List) SetZPath(path string) { l.zPath = path }

func (l *List) ZPath() string { return l.zPath }

func (l *List) At(i int) DisplayCmd { return l.cmds[i] }

func (l *List) All() []DisplayCmd { return l.cmds }

func (l *List) Bounds() frame.Rect { return l.bounds }

func cmdCompare(a, b *DisplayCmd) int {
	if a.ZKey != "" || b.ZKey != "" {
		switch {
		case a.ZKey < b.ZKey:
			return -1
		case a.ZKey > b.ZKey:
			return 1
		}
		return 0
	}
	switch {
	case a.Z < b.Z:
		return -1
	case a.Z > b.Z:
		return 1
	}
	return 0
}

func (l *List) SortStable() {
	n := len(l.cmds)
	if !l.hasZ || n < 2 {
		return
	}
	sorted := true
	for i := 1; i < n; i++ {
		if cmdCompare(&l.cmds[i-1], &l.cmds[i]) > 0 {
			sorted = false
			break
		}
	}
	if sorted {
		return
	}
	idx := make([]int32, n)
	for i := range idx {
		idx[i] = int32(i)
	}
	cmds := l.cmds
	slices.SortStableFunc(idx, func(i, j int32) int {
		return cmdCompare(&cmds[i], &cmds[j])
	})
	for i := 0; i < n; i++ {
		if idx[i] == int32(i) || idx[i] < 0 {
			continue
		}
		tmp := cmds[i]
		cur := i
		for {
			next := int(idx[cur])
			idx[cur] = -1
			if next == i {
				cmds[cur] = tmp
				break
			}
			cmds[cur] = cmds[next]
			cur = next
		}
	}
}

func (l *List) Build(version uint64) *LayerDL {
	dl := &LayerDL{
		cmds:         l.cmds,
		version:      version,
		bounds:       l.bounds,
		hasFixedBG:   l.hasFixedBG,
		fixedScale:   l.fixedScale,
		fixedScrollX: l.fixedScrollX,
		fixedScrollY: l.fixedScrollY,
	}
	var cb []cmdBounds
	if n := len(l.cmds); n > 0 {
		cb = make([]cmdBounds, n)
		for i := range l.cmds {
			r, ok := l.cmds[i].Bounds()
			cb[i] = cmdBounds{r: r, ok: ok}
		}
		dl.cb = cb
	}
	if len(l.pending) > 0 || len(l.fixedSeqs) > 0 {
		posOf := make([]int32, len(l.cmds))
		for i := range l.cmds {
			posOf[l.cmds[i].Seq] = int32(i)
		}
		if len(l.pending) > 0 {
			dl.groups, dl.firstGroupAt = reconstructGroupsWithPos(l.cmds, cb, l.pending, posOf)
		}
		if len(l.fixedSeqs) > 0 {
			total := 0
			for _, r := range l.fixedSeqs {
				if r.last > r.first {
					total += int(r.last - r.first)
				}
			}
			fixedIdx := make([]int32, 0, total)
			for _, r := range l.fixedSeqs {
				for seq := r.first; seq < r.last && int(seq) < len(posOf); seq++ {
					fixedIdx = append(fixedIdx, posOf[seq])
				}
			}
			dl.fixedIdx = fixedIdx
			dl.fixedMark = make([]bool, len(dl.cmds))
			for _, idx := range fixedIdx {
				if idx >= 0 && int(idx) < len(dl.cmds) {
					dl.fixedMark[idx] = true
				}
			}
			dl.fixedOverlay = dl.fixedEligible()
		}
	}
	dl.buildRowIndex()
	l.cmds = nil
	l.bounds = frame.Rect{}
	l.pending = l.pending[:0]
	l.fixedSeqs = l.fixedSeqs[:0]
	l.hasFixedBG = false
	l.fixedScale = 0
	l.fixedScrollX = 0
	l.fixedScrollY = 0
	l.hasZ = false
	return dl
}

func reconstructGroups(cmds []DisplayCmd, cb []cmdBounds, pending []pendingGroup) ([]Group, []int32) {
	posOf := make([]int32, len(cmds))
	for i := range cmds {
		posOf[cmds[i].Seq] = int32(i)
	}
	return reconstructGroupsWithPos(cmds, cb, pending, posOf)
}

func reconstructGroupsWithPos(cmds []DisplayCmd, cb []cmdBounds, pending []pendingGroup, posOf []int32) ([]Group, []int32) {
	firstGroupAt := make([]int32, len(cmds))
	for i := range firstGroupAt {
		firstGroupAt[i] = -1
	}
	mapped := make([]Group, 0, len(pending))
	for _, p := range pending {
		start := int(posOf[p.first])
		end := start + int(p.last-p.first)
		var b frame.Rect
		for i := start; i < end && i < len(cb); i++ {
			if cb[i].ok {
				b = b.Union(cb[i].r)
			}
		}
		mapped = append(mapped, Group{OwnOpacity: p.own, Bounds: b, Start: start, End: end})
	}
	slices.SortStableFunc(mapped, func(a, b Group) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		case a.End > b.End:
			return -1
		case a.End < b.End:
			return 1
		}
		return 0
	})
	groups := make([]Group, 0, len(mapped))
	for idx := range mapped {
		groups = append(groups, mapped[idx])
		firstGroupAt[mapped[idx].Start] = int32(len(groups) - 1)
	}
	return groups, firstGroupAt
}

type LayerDL struct {
	cmds           []DisplayCmd
	version        uint64
	bounds         frame.Rect
	published      bool
	cb             []cmdBounds
	groups         []Group
	firstGroupAt   []int32
	fixedIdx       []int32
	fixedMark      []bool
	fixedOverlay   bool
	fixedMoved     bool
	fixedOverrides map[int32]DisplayCmd
	fixedBounds    map[int32]cmdBounds
	hasFixedBG     bool
	fixedScale     float32
	fixedScrollX   float32
	fixedScrollY   float32
	baseScrollX    float32
	baseScrollY    float32
	rowMin         int32
	rowBuckets     [][]int32
	fixedTop       []int32
}

func (d *LayerDL) fixedEligible() bool {
	if len(d.fixedIdx) == 0 || d.hasFixedBG || d.fixedScale <= 0 {
		return false
	}
	for _, g := range d.groups {
		for _, idx := range d.fixedIdx {
			if int(idx) >= g.Start && int(idx) < g.End {
				return false
			}
		}
	}
	for _, idx := range d.fixedIdx {
		i := int(idx)
		if i < 0 || i >= len(d.cmds) {
			return false
		}
		c := d.cmds[i]
		if c.Blend != "" && c.Blend != "normal" {
			return false
		}
		if c.Filter != "" && c.Filter != "none" {
			return false
		}
		if c.Ring != nil || c.Mask != nil {
			return false
		}
	}
	return true
}

func (d *LayerDL) FixedOverlayEligible() bool {
	return d != nil && d.fixedOverlay
}

func (d *LayerDL) OnlyFixedMoved() bool {
	return d != nil && d.fixedMoved
}

func (d *LayerDL) IsFixedIndex(i int) bool {
	return d != nil && i >= 0 && i < len(d.fixedMark) && d.fixedMark[i]
}

func (d *LayerDL) FixedScrollDev() (int32, int32) {
	if d == nil {
		return 0, 0
	}
	return int32(math.Round(float64(d.fixedScrollX) * float64(d.fixedScale))),
		int32(math.Round(float64(d.fixedScrollY) * float64(d.fixedScale)))
}

func (d *LayerDL) FixedIndices() []int32 {
	if !d.FixedOverlayEligible() {
		return nil
	}
	return d.fixedIdx
}

func (d *LayerDL) TranslateFixed(newScrollX, newScrollY float64) (*LayerDL, frame.Rect, bool) {
	if d == nil || d.hasFixedBG || d.fixedScale <= 0 {
		return nil, frame.Rect{}, false
	}
	baseX, baseY := d.baseScrollX, d.baseScrollY
	if d.fixedOverrides == nil {
		baseX, baseY = d.fixedScrollX, d.fixedScrollY
	}
	oldDX := int32(math.Round(float64(d.fixedScrollX) * float64(d.fixedScale)))
	oldDY := int32(math.Round(float64(d.fixedScrollY) * float64(d.fixedScale)))
	newDX := int32(math.Round(newScrollX * float64(d.fixedScale)))
	newDY := int32(math.Round(newScrollY * float64(d.fixedScale)))
	if len(d.fixedIdx) == 0 || (newDX == oldDX && newDY == oldDY) {
		return d, frame.Rect{}, true
	}
	dx := newDX - int32(math.Round(float64(baseX)*float64(d.fixedScale)))
	dy := newDY - int32(math.Round(float64(baseY)*float64(d.fixedScale)))
	overrides := make(map[int32]DisplayCmd, len(d.fixedIdx))
	fbounds := make(map[int32]cmdBounds, len(d.fixedIdx))
	var dirty frame.Rect
	addDirty := func(r frame.Rect) {
		if r.Empty() {
			return
		}
		if dirty.Empty() {
			dirty = r
		} else {
			dirty = dirty.Union(r)
		}
	}
	for _, idx := range d.fixedIdx {
		i := int(idx)
		if i < 0 || i >= len(d.cmds) {
			continue
		}
		if prev, ok := d.fixedBounds[idx]; ok {
			if prev.ok {
				addDirty(prev.r)
			}
		} else if len(d.cb) == len(d.cmds) && d.cb[i].ok {
			addDirty(d.cb[i].r)
		} else if oldR, ok := d.cmds[i].Bounds(); ok {
			addDirty(oldR)
		}
		c := d.cmds[i]
		c.Rect.X0 += dx
		c.Rect.X1 += dx
		c.Rect.Y0 += dy
		c.Rect.Y1 += dy
		if !c.Clip.Empty() {
			c.Clip.X0 += dx
			c.Clip.X1 += dx
			c.Clip.Y0 += dy
			c.Clip.Y1 += dy
		}
		if c.Kind == CmdText && len(c.Text.Glyphs) > 0 {
			glyphs := make([]GlyphRun, len(c.Text.Glyphs))
			copy(glyphs, c.Text.Glyphs)
			for j := range glyphs {
				glyphs[j].X += dx
				glyphs[j].Y += dy
			}
			c.Text.Glyphs = glyphs
		}
		overrides[idx] = c
		if newR, ok := c.Bounds(); ok {
			addDirty(newR)
			fbounds[idx] = cmdBounds{r: newR, ok: true}
		} else {
			fbounds[idx] = cmdBounds{}
		}
	}
	bounds := d.bounds
	if !dirty.Empty() {
		if bounds.Empty() {
			bounds = dirty
		} else {
			bounds = bounds.Union(dirty)
		}
	}
	return &LayerDL{
		cmds:           d.cmds,
		version:        d.version,
		bounds:         bounds,
		cb:             d.cb,
		groups:         d.groups,
		firstGroupAt:   d.firstGroupAt,
		fixedIdx:       d.fixedIdx,
		fixedMark:      d.fixedMark,
		fixedOverlay:   d.fixedOverlay,
		fixedMoved:     true,
		fixedOverrides: overrides,
		fixedBounds:    fbounds,
		hasFixedBG:     d.hasFixedBG,
		fixedScale:     d.fixedScale,
		fixedScrollX:   float32(newScrollX),
		fixedScrollY:   float32(newScrollY),
		baseScrollX:    baseX,
		baseScrollY:    baseY,
		rowMin:         d.rowMin,
		rowBuckets:     d.rowBuckets,
		fixedTop:       d.fixedTop,
	}, dirty, true
}

type cmdBounds struct {
	r  frame.Rect
	ok bool
}

func (d *LayerDL) Publish() *LayerDL {
	if d.published {
		panic("paint: LayerDL published twice; a display list is frozen after publication")
	}
	d.published = true
	return d
}

func (d *LayerDL) Frozen() bool { return d.published }

func (d *LayerDL) Version() uint64 { return d.version }

func (d *LayerDL) Extent() frame.Rect { return d.bounds }

func (d *LayerDL) Bounds() frame.Rect { return d.bounds }

func (d *LayerDL) Len() int { return len(d.cmds) }

func (d *LayerDL) At(i int) DisplayCmd {
	if len(d.fixedOverrides) > 0 {
		if c, ok := d.fixedOverrides[int32(i)]; ok {
			return c
		}
	}
	return d.cmds[i]
}

func (d *LayerDL) All() []DisplayCmd { return d.cmds }

func (d *LayerDL) Groups() []Group { return d.groups }

func (d *LayerDL) GroupAt(i int) (Group, bool) {
	if i < 0 || i >= len(d.firstGroupAt) {
		return Group{}, false
	}
	gi := d.firstGroupAt[i]
	if gi < 0 {
		return Group{}, false
	}
	return d.groups[gi], true
}

func ContentDamage(before, after frame.Content) frame.Rect {
	old, oldOK := before.(*LayerDL)
	next, nextOK := after.(*LayerDL)
	if !oldOK || !nextOK || old.Version() != next.Version() {
		var dirty frame.Rect
		if before != nil {
			dirty = before.Extent()
		}
		if after != nil {
			dirty = dirty.Union(after.Extent())
		}
		return dirty
	}
	var dirty frame.Rect
	add := func(cmd DisplayCmd) {
		if bounds, ok := cmd.Bounds(); ok {
			dirty = dirty.Union(bounds)
		}
	}
	if len(old.cmds) == len(next.cmds) {
		for i, cmd := range old.cmds {
			if !sameCommand(cmd, next.cmds[i]) {
				add(cmd)
				add(next.cmds[i])
			}
		}
		return dirty.Union(groupDamage(old, next))
	}
	start, oldEnd, newEnd := 0, len(old.cmds), len(next.cmds)
	for start < oldEnd && start < newEnd && sameCommand(old.cmds[start], next.cmds[start]) {
		start++
	}
	for oldEnd > start && newEnd > start && sameCommand(old.cmds[oldEnd-1], next.cmds[newEnd-1]) {
		oldEnd--
		newEnd--
	}
	for _, cmd := range old.cmds[start:oldEnd] {
		add(cmd)
	}
	for _, cmd := range next.cmds[start:newEnd] {
		add(cmd)
	}
	return dirty.Union(groupDamage(old, next))
}

func groupDamage(a, b *LayerDL) frame.Rect {
	var dirty frame.Rect
	if len(a.groups) != len(b.groups) {
		for _, g := range a.groups {
			dirty = dirty.Union(g.Bounds)
		}
		for _, g := range b.groups {
			dirty = dirty.Union(g.Bounds)
		}
		return dirty
	}
	for k := range a.groups {
		if a.groups[k] != b.groups[k] {
			dirty = dirty.Union(a.groups[k].Bounds)
			dirty = dirty.Union(b.groups[k].Bounds)
		}
	}
	return dirty
}

func sameCommand(a, b DisplayCmd) bool {
	return a.Kind == b.Kind && a.Rect == b.Rect && a.Color == b.Color &&
		a.Border == b.Border && a.Radius == b.Radius && a.Opacity == b.Opacity &&
		a.Clip == b.Clip && a.Z == b.Z && a.ZKey == b.ZKey && a.Filter == b.Filter && a.BackdropFilter == b.BackdropFilter && a.Blend == b.Blend &&
		a.Text.Color == b.Text.Color && slices.Equal(a.Text.Glyphs, b.Text.Glyphs) &&
		a.Image.SrcBox == b.Image.SrcBox && sameImage(a.Image.Src, b.Image.Src) && sameImage(a.Mask, b.Mask) &&
		a.Gradient.Angle == b.Gradient.Angle && slices.Equal(a.Gradient.Stops, b.Gradient.Stops) &&
		a.RadialGradient.Cx == b.RadialGradient.Cx && a.RadialGradient.Cy == b.RadialGradient.Cy &&
		a.RadialGradient.Rx == b.RadialGradient.Rx && a.RadialGradient.Ry == b.RadialGradient.Ry &&
		slices.Equal(a.RadialGradient.Stops, b.RadialGradient.Stops)
}

func sameImage(a, b image.Image) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	typ := reflect.TypeOf(a)
	return typ == reflect.TypeOf(b) && typ.Comparable() && a == b
}

func (d *LayerDL) CachedIntersects(i int, r frame.Rect) bool {
	if len(d.fixedBounds) > 0 {
		if b, ok := d.fixedBounds[int32(i)]; ok {
			return b.ok && b.r.Intersects(r)
		}
	}
	if len(d.cb) == len(d.cmds) && i >= 0 && i < len(d.cmds) {
		return d.cb[i].ok && d.cb[i].r.Intersects(r)
	}
	return d.cmds[i].Intersects(r)
}

func (d *LayerDL) Intersecting(r frame.Rect) []DisplayCmd {
	lo, hi := -1, -1
	if len(d.cb) == len(d.cmds) {
		for i := range d.cmds {
			if !d.cb[i].ok || !d.cb[i].r.Intersects(r) {
				continue
			}
			if lo < 0 {
				lo = i
			}
			hi = i
		}
	} else {
		for i := range d.cmds {
			if !d.cmds[i].Intersects(r) {
				continue
			}
			if lo < 0 {
				lo = i
			}
			hi = i
		}
	}
	if lo < 0 {
		return nil
	}
	return d.cmds[lo : hi+1 : hi+1]
}

func floorDivTile(v int32) int32 {
	ts := int32(frame.TileSize)
	if v >= 0 {
		return v / ts
	}
	return -((-v + ts - 1) / ts)
}

func (d *LayerDL) buildRowIndex() {
	n := len(d.cmds)
	if n < 64 || d.bounds.Empty() {
		return
	}
	minRow := floorDivTile(d.bounds.Y0)
	maxRow := floorDivTile(d.bounds.Y1 - 1)
	numRows := int(maxRow - minRow + 1)
	if numRows <= 1 || numRows > 65536 {
		return
	}
	buckets := make([][]int32, numRows)
	var fixedTop []int32
	for i := 0; i < n; {
		next := i + 1
		var r frame.Rect
		var ok bool
		if grp, isGrp := d.GroupAt(i); isGrp {
			r, ok = grp.Bounds, !grp.Bounds.Empty()
			next = grp.End
		} else if len(d.cb) == n {
			r, ok = d.cb[i].r, d.cb[i].ok
		} else {
			r, ok = d.cmds[i].Bounds()
		}
		isFixed := false
		if d.fixedMark != nil {
			for k := i; k < next; k++ {
				if d.fixedMark[k] {
					isFixed = true
					break
				}
			}
		}
		if isFixed || !ok {
			fixedTop = append(fixedTop, int32(i))
			i = next
			continue
		}
		r0 := floorDivTile(r.Y0)
		r1 := floorDivTile(r.Y1 - 1)
		if r0 < minRow {
			r0 = minRow
		}
		if r1 > maxRow {
			r1 = maxRow
		}
		for row := r0; row <= r1; row++ {
			bi := int(row - minRow)
			buckets[bi] = append(buckets[bi], int32(i))
		}
		i = next
	}
	d.rowMin = minRow
	d.rowBuckets = buckets
	d.fixedTop = fixedTop
}

func (d *LayerDL) ForEachTopLevelInRect(b frame.Rect, fn func(i int) error) error {
	if d == nil || len(d.cmds) == 0 {
		return nil
	}
	if len(d.rowBuckets) > 0 && !b.Empty() {
		r0 := floorDivTile(b.Y0)
		r1 := floorDivTile(b.Y1 - 1)
		if r0 == r1 {
			var bucket []int32
			bi := int(r0 - d.rowMin)
			if bi >= 0 && bi < len(d.rowBuckets) {
				bucket = d.rowBuckets[bi]
			}
			fixed := d.fixedTop
			biIdx, fiIdx := 0, 0
			for biIdx < len(bucket) && fiIdx < len(fixed) {
				var idx int
				if bucket[biIdx] < fixed[fiIdx] {
					idx = int(bucket[biIdx])
					biIdx++
				} else {
					idx = int(fixed[fiIdx])
					fiIdx++
				}
				if err := fn(idx); err != nil {
					return err
				}
			}
			for ; biIdx < len(bucket); biIdx++ {
				if err := fn(int(bucket[biIdx])); err != nil {
					return err
				}
			}
			for ; fiIdx < len(fixed); fiIdx++ {
				if err := fn(int(fixed[fiIdx])); err != nil {
					return err
				}
			}
			return nil
		}
	}
	for i := 0; i < len(d.cmds); {
		if err := fn(i); err != nil {
			return err
		}
		if grp, ok := d.GroupAt(i); ok {
			i = grp.End
		} else {
			i++
		}
	}
	return nil
}
