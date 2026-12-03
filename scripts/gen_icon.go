package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func sdRoundBox(px, py, cx, cy, hx, hy, r float64) float64 {
	dx := math.Abs(px-cx) - (hx - r)
	dy := math.Abs(py-cy) - (hy - r)
	outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	inside := math.Min(math.Max(dx, dy), 0)
	return outside + inside - r
}

func distEllipse(px, py, cx, cy, rx, ry float64) float64 {
	nx := (px - cx) / rx
	ny := (py - cy) / ry
	norm := math.Hypot(nx, ny)
	if norm < 1e-6 {
		return math.Min(rx, ry)
	}
	grad := math.Hypot(nx/rx, ny/ry)
	return math.Abs(norm-1.0) / grad
}

func distLowerHalfEllipse(px, py, cx, cy, rx, ry float64) float64 {
	if py >= cy {
		return distEllipse(px, py, cx, cy, rx, ry)
	}
	dLeft := math.Hypot(px-(cx-rx), py-cy)
	dRight := math.Hypot(px-(cx+rx), py-cy)
	return math.Min(dLeft, dRight)
}

func distVertSegment(px, py, x0, y1, y2 float64) float64 {
	cy := math.Max(y1, math.Min(y2, py))
	return math.Hypot(px-x0, py-cy)
}

func blendOver(dst, src color.NRGBA) color.NRGBA {
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1.0-sa)
	if outA <= 0 {
		return color.NRGBA{}
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1.0-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1.0-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1.0-sa)) / outA
	return color.NRGBA{
		R: uint8(math.Round(r)),
		G: uint8(math.Round(g)),
		B: uint8(math.Round(b)),
		A: uint8(math.Round(outA * 255.0)),
	}
}

func sampleBrandMark(u, v float64) color.NRGBA {
	boxDist := sdRoundBox(u, v, 14.0, 14.0, 13.0, 13.0, 6.0)
	if boxDist > 0 {
		return color.NRGBA{0, 0, 0, 0}
	}

	// Subtle vertical dark-slate gradient inside the squircle
	t := math.Max(0, math.Min(1, (v-1.0)/26.0))
	c := color.NRGBA{
		R: uint8(math.Round(24*(1-t) + 17*t)),
		G: uint8(math.Round(29*(1-t) + 20*t)),
		B: uint8(math.Round(38*(1-t) + 27*t)),
		A: 255,
	}

	// 1px border (#28303D)
	if boxDist > -0.95 {
		c = blendOver(c, color.NRGBA{40, 48, 61, 255})
	}

	halfStroke := 0.85

	// Lower cylinder section (#E6E8EC at 65% opacity)
	dLower := math.Min(
		distLowerHalfEllipse(u, v, 14.0, 19.5, 6.5, 2.5),
		math.Min(
			distVertSegment(u, v, 7.5, 14.0, 19.5),
			distVertSegment(u, v, 20.5, 14.0, 19.5),
		),
	)
	if dLower <= halfStroke {
		c = blendOver(c, color.NRGBA{230, 232, 236, 170})
	}

	// Upper & middle emerald cylinder (#10B981)
	dUpper := math.Min(
		distEllipse(u, v, 14.0, 8.5, 6.5, 2.5),
		math.Min(
			distLowerHalfEllipse(u, v, 14.0, 14.0, 6.5, 2.5),
			math.Min(
				distVertSegment(u, v, 7.5, 8.5, 14.0),
				distVertSegment(u, v, 20.5, 8.5, 14.0),
			),
		),
	)
	if dUpper <= halfStroke {
		c = blendOver(c, color.NRGBA{16, 185, 129, 255})
	}

	return c
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func main() {
	const size = 1024
	const ss = 4 // 4x4 supersampling for crisp anti-aliased edges

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var rSum, gSum, bSum, aSum float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := ((float64(x) + (float64(sx)+0.5)/ss) / float64(size)) * 28.0
					v := ((float64(y) + (float64(sy)+0.5)/ss) / float64(size)) * 28.0
					s := sampleBrandMark(u, v)
					sa := float64(s.A) / 255.0
					rSum += float64(s.R) * sa
					gSum += float64(s.G) * sa
					bSum += float64(s.B) * sa
					aSum += sa
				}
			}
			samples := float64(ss * ss)
			avgA := aSum / samples
			if avgA > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(math.Round((rSum / samples) / avgA)),
					G: uint8(math.Round((gSum / samples) / avgA)),
					B: uint8(math.Round((bSum / samples) / avgA)),
					A: uint8(math.Round(avgA * 255.0)),
				})
			}
		}
	}

	for _, out := range []string{"build/appicon.png", "cmd/mysqlvault-desktop/appicon.png"} {
		if err := writePNG(out, img); err != nil {
			panic(err)
		}
	}

	svg := `<svg width="64" height="64" viewBox="0 0 28 28" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="1" y="1" width="26" height="26" rx="6" fill="#14181F" stroke="#28303D"/>
  <ellipse cx="14" cy="8.5" rx="6.5" ry="2.5" stroke="#10B981" stroke-width="1.6"/>
  <path d="M7.5 8.5V14C7.5 15.38 10.41 16.5 14 16.5C17.59 16.5 20.5 15.38 20.5 14V8.5" stroke="#10B981" stroke-width="1.6"/>
  <path d="M7.5 14V19.5C7.5 20.88 10.41 22 14 22C17.59 22 20.5 20.88 20.5 19.5V14" stroke="#E6E8EC" stroke-opacity="0.65" stroke-width="1.6"/>
</svg>
`
	if err := os.MkdirAll("frontend/public", 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile("frontend/public/favicon.svg", []byte(svg), 0o644); err != nil {
		panic(err)
	}
}