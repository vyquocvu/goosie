package paint_test

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/raster"
)

type remainderReport struct {
	fixtures     int
	boxes        int
	nonIntegralY int
	nonIntegralX int
	bucketsY     [10]int
	bucketsX     [10]int
	inflation    float64
	textRuns     int
	baselineErr  float64
	worstFile    string
	worstDrift   float32
}

func bucketOf(v float32) int {
	f := v - float32(math.Floor(float64(v)))
	i := int(f * 10)
	if i < 0 {
		i = 0
	}
	if i > 9 {
		i = 9
	}
	return i
}

func corpusFiles(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", "render")
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ".html" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	sort.Strings(files)
	return files
}

func TestSubpixelBoundaryReport(t *testing.T) {
	if testing.Short() {
		t.Skip("corpus walk is a diagnostic, skipped in -short")
	}
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatalf("fonts: %v", err)
	}
	files := corpusFiles(t)
	var rep remainderReport
	const scale = float32(1)
	for _, file := range files {
		html, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		rep.fixtures++
		var fileInflation float64
		var fileBoxes int
		var fileNonInt int
		var fileDrift float32
		func() {
			sess, err := engine.NewSession(string(html), nil, 800, engine.WithViewportH(600), engine.WithMetrics(fonts))
			if err != nil {
				t.Errorf("%s: %v", file, err)
				return
			}
			defer sess.Close()
			if sess.Arena == nil {
				return
			}
			for i := range sess.Arena.Objects {
				obj := &sess.Arena.Objects[i]
				if obj.Style == nil {
					continue
				}
				x0, y0, x1, y1 := obj.BorderRect()
				if x1-x0 <= 0 || y1-y0 <= 0 {
					continue
				}
				rep.boxes++
				fileBoxes++
				dy0 := y0 * scale
				dx0 := x0 * scale
				rep.bucketsY[bucketOf(dy0)]++
				rep.bucketsX[bucketOf(dx0)]++
				if dy0 != float32(math.Floor(float64(dy0))) {
					rep.nonIntegralY++
					fileNonInt++
				}
				if dx0 != float32(math.Floor(float64(dx0))) {
					rep.nonIntegralX++
				}
				devH := math.Ceil(float64(y1*scale)) - math.Floor(float64(dy0))
				infl := devH - float64(y1-y0)
				rep.inflation += infl
				fileInflation += infl
				drift := float32(math.Ceil(float64(y1*scale))) - y1*scale
				if drift > fileDrift {
					fileDrift = drift
				}
				if obj.Node != nil && obj.Node.Text() {
					rep.textRuns++
					rep.baselineErr += float64(math.Floor(float64(dy0))) - float64(dy0)
				}
			}
		}()
		t.Logf("FIXTURE %s boxes=%d nonintY=%d inflation=%.3f bottomDrift=%.3f",
			filepath.ToSlash(file), fileBoxes, fileNonInt, fileInflation, fileDrift)
		if fileDrift > rep.worstDrift {
			rep.worstDrift = fileDrift
			rep.worstFile = file
		}
	}
	pct := func(n, total int) float64 {
		if total == 0 {
			return 0
		}
		return 100 * float64(n) / float64(total)
	}
	t.Logf("SUMMARY fixtures=%d boxes=%d nonIntegralY=%.2f%% nonIntegralX=%.2f%%",
		rep.fixtures, rep.boxes, pct(rep.nonIntegralY, rep.boxes), pct(rep.nonIntegralX, rep.boxes))
	for i := range rep.bucketsY {
		t.Logf("BUCKET y [%.1f,%.1f) %6.2f%%   x %6.2f%%",
			float64(i)/10, float64(i+1)/10,
			pct(rep.bucketsY[i], rep.boxes), pct(rep.bucketsX[i], rep.boxes))
	}
	t.Logf("INFLATION total=%.1f mean=%.4f px/box  TEXT runs=%d meanBaselineErr=%.4f px",
		rep.inflation, rep.inflation/float64(rep.boxes), rep.textRuns, rep.baselineErr/float64(rep.textRuns))
	t.Logf("WORST bottomDrift=%.3f in %s", rep.worstDrift, filepath.ToSlash(rep.worstFile))
}
