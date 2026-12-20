package shot

import "image"

// printSide is the fingerprint grid's side: a frame is reduced to
// printSide×printSide cells of mean luminance.
const printSide = 16

// Print is a frame's fingerprint: the mean luminance of each grid cell.
// The zero Print means none was taken.
type Print [printSide * printSide]uint8

// Fingerprint reduces img to its Print.
func Fingerprint(img *image.RGBA) Print {
	var p Print
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return p
	}
	var sum, n [printSide * printSide]uint64
	for y := 0; y < h; y++ {
		cy := y * printSide / h
		row := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			c := cy*printSide + x*printSide/w
			px := row[x*4 : x*4+3]
			sum[c] += (299*uint64(px[0]) + 587*uint64(px[1]) + 114*uint64(px[2])) / 1000
			n[c]++
		}
	}
	for i := range p {
		if n[i] > 0 {
			p[i] = uint8(sum[i] / n[i])
		}
	}
	return p
}

// The thresholds Redrawn uses, picked by judgment: a hover highlight or a
// blinking caret moves a cell by a few levels, a menu, dialog or scroll
// moves many cells by far more.
const (
	cellChange   = 16 // a cell whose luminance moved more than this changed
	cellsChanged = 3  // this many changed cells mean the content changed
	meanChange   = 4  // or a mean move over all cells above this
)

// Redrawn reports whether two fingerprints show different content. A
// zero Print on either side compares as unchanged: nothing to compare.
func Redrawn(was, now Print) bool {
	if was == (Print{}) || now == (Print{}) {
		return false
	}
	changed, total := 0, 0
	for i := range was {
		d := int(was[i]) - int(now[i])
		if d < 0 {
			d = -d
		}
		total += d
		if d > cellChange {
			changed++
		}
	}
	return changed >= cellsChanged || total > meanChange*len(was)
}
