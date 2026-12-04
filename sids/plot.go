package main

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func seriesFrom(raws [][]byte) (f32s, w4s, angs []point) {
	for _, b := range raws {
		head := payloadOf(b)
		if len(head) < 0x18 {
			continue
		}
		x := math.Float32frombits(binary.LittleEndian.Uint32(head[0x10:0x14]))
		y := math.Float32frombits(binary.LittleEndian.Uint32(head[0x14:0x18]))
		if !finite(float64(x)) || !finite(float64(y)) {
			continue
		}
		px, py := liveAim.place(float64(x), float64(y))
		f32s = append(f32s, point{X: px, Y: py})
		if len(head) >= 8 && head[0] == 0 {
			wx := int16(binary.LittleEndian.Uint16(head[4:6]))
			wy := int16(binary.LittleEndian.Uint16(head[6:8]))
			w4s = append(w4s, point{X: float64(wx), Y: float64(wy)})
		}
		if len(head) >= 0x2e && head[0] == 0 {
			ax := int(binary.LittleEndian.Uint16(head[0x2a:0x2c])) - 0x800
			ay := int(binary.LittleEndian.Uint16(head[0x2c:0x2e])) - 0x800
			angs = append(angs, point{X: float64(ax), Y: float64(ay)})
		}
	}
	return f32s, w4s, angs
}

func payloadOf(b []byte) []byte {
	if len(b) >= 5 && b[0] == 0x88 {
		n := int(binary.LittleEndian.Uint32(b[1:5]))
		if n > 0 && 5+n <= len(b) {
			return b[5 : 5+n]
		}
	}
	return b
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func writeBahnPNG(path string, f32s, i16s, angs []point) error {
	const (
		w = 960
		h = 420
	)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, color.RGBA{248, 248, 246, 255})
	drawText(img, 12, 10, "sids bahn", color.RGBA{40, 40, 40, 255}, 2)
	pad, gap, top := 12, 10, 36
	pw := (w - 2*pad - 2*gap) / 3
	ph := h - top - pad
	panels := []struct {
		label string
		pts   []point
		ink   color.RGBA
	}{
		{"f32", f32s, color.RGBA{20, 70, 160, 255}},
		{"w4", i16s, color.RGBA{20, 120, 70, 255}},
		{"w2a", angs, color.RGBA{170, 40, 40, 255}},
	}
	for i, p := range panels {
		x := pad + i*(pw+gap)
		rect := image.Rect(x, top, x+pw, top+ph)
		drawPanel(img, rect, p.label, p.pts, p.ink)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func drawPanel(img *image.RGBA, r image.Rectangle, label string, pts []point, ink color.RGBA) {
	fillRect(img, r, color.RGBA{255, 255, 255, 255})
	strokeRect(img, r, color.RGBA{180, 180, 180, 255})
	title := label
	if len(pts) == 0 {
		title += " leer"
	} else {
		title += " " + itoa(len(pts))
	}
	drawText(img, r.Min.X+8, r.Min.Y+8, title, color.RGBA{40, 40, 40, 255}, 2)
	inner := image.Rect(r.Min.X+8, r.Min.Y+28, r.Max.X-8, r.Max.Y-8)
	if len(pts) == 0 {
		drawText(img, inner.Min.X+8, inner.Min.Y+inner.Dy()/2, "leer", color.RGBA{160, 160, 160, 255}, 2)
		return
	}
	minX, minY, maxX, maxY := pts[0].X, pts[0].Y, pts[0].X, pts[0].Y
	for _, p := range pts[1:] {
		if p.X < minX {
			minX = p.X
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	spanX := maxX - minX
	spanY := maxY - minY
	if spanX < 1 {
		spanX = 1
		minX -= 0.5
		maxX += 0.5
	}
	if spanY < 1 {
		spanY = 1
		minY -= 0.5
		maxY += 0.5
	}
	padX := spanX * 0.08
	padY := spanY * 0.08
	minX -= padX
	maxX += padX
	minY -= padY
	maxY += padY
	mapPt := func(p point) (int, int) {
		sx := float64(inner.Min.X) + (p.X-minX)/(maxX-minX)*float64(inner.Dx()-1)
		sy := float64(inner.Max.Y-1) - (p.Y-minY)/(maxY-minY)*float64(inner.Dy()-1)
		return int(sx), int(sy)
	}
	if minX <= 0 && maxX >= 0 {
		x, _ := mapPt(point{X: 0, Y: minY})
		line(img, x, inner.Min.Y, x, inner.Max.Y-1, color.RGBA{220, 220, 220, 255})
	}
	if minY <= 0 && maxY >= 0 {
		_, y := mapPt(point{X: minX, Y: 0})
		line(img, inner.Min.X, y, inner.Max.X-1, y, color.RGBA{220, 220, 220, 255})
	}
	x0, y0 := mapPt(pts[0])
	dot(img, x0, y0, ink)
	for _, p := range pts[1:] {
		x1, y1 := mapPt(p)
		line(img, x0, y0, x1, y1, ink)
		dot(img, x1, y1, ink)
		x0, y0 = x1, y1
	}
}

func fill(img *image.RGBA, c color.RGBA) {
	fillRect(img, img.Bounds(), c)
}

func fillRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func strokeRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	if r.Empty() {
		return
	}
	for x := r.Min.X; x < r.Max.X; x++ {
		img.SetRGBA(x, r.Min.Y, c)
		img.SetRGBA(x, r.Max.Y-1, c)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		img.SetRGBA(r.Min.X, y, c)
		img.SetRGBA(r.Max.X-1, y, c)
	}
}

func line(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx := absInt(x1 - x0)
	dy := -absInt(y1 - y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx + dy
	for {
		if image.Pt(x0, y0).In(img.Bounds()) {
			img.SetRGBA(x0, y0, c)
		}
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

func dot(img *image.RGBA, x, y int, c color.RGBA) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			p := image.Pt(x+dx, y+dy)
			if p.In(img.Bounds()) {
				img.SetRGBA(p.X, p.Y, c)
			}
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// 5x7 glyphs, bit 4 is the leftmost pixel.
var glyphs = map[byte][7]byte{
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x10, 0x1E, 0x01, 0x01, 0x1E},
	'6': {0x0E, 0x10, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x01, 0x0E},
	'a': {0x00, 0x0E, 0x01, 0x0F, 0x11, 0x11, 0x0F},
	'b': {0x10, 0x10, 0x1E, 0x11, 0x11, 0x11, 0x1E},
	'd': {0x01, 0x01, 0x0F, 0x11, 0x11, 0x11, 0x0F},
	'e': {0x00, 0x0E, 0x11, 0x1F, 0x10, 0x10, 0x0E},
	'f': {0x07, 0x04, 0x0E, 0x04, 0x04, 0x04, 0x04},
	'h': {0x10, 0x10, 0x16, 0x19, 0x11, 0x11, 0x11},
	'i': {0x04, 0x00, 0x0C, 0x04, 0x04, 0x04, 0x0E},
	'l': {0x0C, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'm': {0x00, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'n': {0x00, 0x16, 0x19, 0x11, 0x11, 0x11, 0x11},
	'r': {0x00, 0x16, 0x19, 0x10, 0x10, 0x10, 0x10},
	's': {0x00, 0x0F, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'w': {0x00, 0x11, 0x11, 0x15, 0x15, 0x0A, 0x0A},
	'z': {0x00, 0x1F, 0x01, 0x02, 0x04, 0x08, 0x1F},
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
}

func drawText(img *image.RGBA, x, y int, s string, c color.RGBA, scale int) {
	if scale < 1 {
		scale = 1
	}
	for i := 0; i < len(s); i++ {
		g, ok := glyphs[s[i]]
		if !ok {
			g = glyphs[' ']
		}
		for row := 0; row < 7; row++ {
			bits := g[row]
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						px := x + col*scale + sx
						py := y + row*scale + sy
						if image.Pt(px, py).In(img.Bounds()) {
							img.SetRGBA(px, py, c)
						}
					}
				}
			}
		}
		x += 6 * scale
	}
}
