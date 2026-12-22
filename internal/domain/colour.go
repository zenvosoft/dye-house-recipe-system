package domain

import (
	"fmt"
	"math"
	"strings"
)

// Lab is a colour in CIELAB. All values of one shade must be measured with
// the same illuminant, observer and geometry.
type Lab struct {
	L float64 `json:"l"`
	A float64 `json:"a"`
	B float64 `json:"b"`
}

// String prints the three coordinates.
func (x Lab) String() string { return fmt.Sprintf("L* %.2f  a* %.2f  b* %.2f", x.L, x.A, x.B) }

// Chroma is the distance from grey.
func (x Lab) Chroma() float64 { return math.Hypot(x.A, x.B) }

func (x Lab) hue() float64 {
	h := math.Atan2(x.B, x.A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return h
}

// Hex is an approximate screen colour (sRGB, D65). It is a hint for people,
// never a basis for a decision.
func (x Lab) Hex() string {
	fy := (x.L + 16) / 116
	inv := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * 36.0 / 841 * (t - 4.0/29)
	}
	X, Y, Z := 0.95047*inv(fy+x.A/500), inv(fy), 1.08883*inv(fy-x.B/200)
	channel := func(v float64) int {
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return int(math.Round(min(max(v, 0), 1) * 255))
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(3.2406*X-1.5372*Y-0.4986*Z), channel(-0.9689*X+1.8758*Y+0.0415*Z), channel(0.0557*X-0.2040*Y+1.0570*Z))
}

// Colour difference formulas.
const (
	CMC21  = "cmc21"  // CMC (2:1), usual for textiles
	DE2000 = "de2000" // CIEDE2000 (1:1:1)
	DE76   = "de76"   // plain distance
)

// FormulaLabel is the display name of a formula.
func FormulaLabel(f string) string {
	switch f {
	case CMC21:
		return "ΔE CMC(2:1)"
	case DE2000:
		return "ΔE 2000"
	case DE76:
		return "ΔE*ab"
	}
	return f
}

// Diff is a sample compared with a standard.
type Diff struct {
	DL, DA, DB float64
	DC, DH     float64 // chroma and hue difference; DH has the sign of the hue angle
	DE         float64
	Formula    string
	Words      string
}

// Compare calculates the difference of a sample from its standard.
func Compare(std, smp Lab, formula string) Diff {
	d := Diff{DL: smp.L - std.L, DA: smp.A - std.A, DB: smp.B - std.B, DC: smp.Chroma() - std.Chroma(), Formula: formula}
	d.DH = math.Sqrt(max(d.DA*d.DA+d.DB*d.DB-d.DC*d.DC, 0))
	if std.A*smp.B-std.B*smp.A < 0 {
		d.DH = -d.DH
	}
	switch formula {
	case CMC21:
		d.DE = deltaCMC(std, d, 2, 1)
	case DE2000:
		d.DE = delta2000(std, smp)
	default:
		d.DE = math.Sqrt(d.DL*d.DL + d.DA*d.DA + d.DB*d.DB)
	}
	d.Words = words(std, d)
	return d
}

// words describes the difference the way a dyer reads it.
func words(std Lab, d Diff) string {
	var out []string
	add := func(v float64, up, down string) {
		if v >= 0.2 {
			out = append(out, up)
		} else if v <= -0.2 {
			out = append(out, down)
		}
	}
	add(d.DL, "lighter", "darker")
	if std.Chroma() < 5 {
		// The hue of a grey is not meaningful; the axes are.
		add(d.DA, "redder", "greener")
		add(d.DB, "yellower", "bluer")
	} else {
		add(d.DC, "brighter", "duller")
		add(d.DA, "redder", "greener")
		add(d.DB, "yellower", "bluer")
	}
	if len(out) == 0 {
		return "no visible direction"
	}
	return strings.Join(out, ", ")
}

// deltaCMC is the CMC l:c formula (BS 6923, ISO 105-J03). The ellipsoid is
// placed on the standard, so standard and sample cannot be exchanged.
func deltaCMC(std Lab, d Diff, l, c float64) float64 {
	sl := 0.511
	if std.L >= 16 {
		sl = 0.040975 * std.L / (1 + 0.01765*std.L)
	}
	c1 := std.Chroma()
	sc := 0.0638*c1/(1+0.0131*c1) + 0.638
	h := std.hue()
	rad := math.Pi / 180
	t := 0.36 + math.Abs(0.4*math.Cos((h+35)*rad))
	if h >= 164 && h <= 345 {
		t = 0.56 + math.Abs(0.2*math.Cos((h+168)*rad))
	}
	c4 := c1 * c1 * c1 * c1
	f := math.Sqrt(c4 / (c4 + 1900))
	sh := sc * (f*t + 1 - f)
	return math.Sqrt(sq(d.DL/(l*sl)) + sq(d.DC/(c*sc)) + sq(d.DH/sh))
}

func sq(v float64) float64 { return v * v }

// delta2000 is CIEDE2000 with all weights 1 (ISO/CIE 11664-6).
func delta2000(x, y Lab) float64 {
	rad := math.Pi / 180
	pow7 := func(v float64) float64 { return math.Pow(v, 7) }
	mean := (x.Chroma() + y.Chroma()) / 2
	g := 0.5 * (1 - math.Sqrt(pow7(mean)/(pow7(mean)+pow7(25))))
	x.A, y.A = x.A*(1+g), y.A*(1+g)
	c1, c2 := x.Chroma(), y.Chroma()
	h1, h2 := x.hue(), y.hue()
	if c1 == 0 {
		h1 = 0
	}
	if c2 == 0 {
		h2 = 0
	}
	dh := 0.0
	if c1*c2 != 0 {
		dh = h2 - h1
		if dh > 180 {
			dh -= 360
		} else if dh < -180 {
			dh += 360
		}
	}
	dl, dc, dH := y.L-x.L, c2-c1, 2*math.Sqrt(c1*c2)*math.Sin(dh/2*rad)
	lm, cm, hm := (x.L+y.L)/2, (c1+c2)/2, h1+h2
	if c1*c2 != 0 {
		switch {
		case math.Abs(h1-h2) <= 180:
			hm /= 2
		case h1+h2 < 360:
			hm = (hm + 360) / 2
		default:
			hm = (hm - 360) / 2
		}
	}
	t := 1 - 0.17*math.Cos((hm-30)*rad) + 0.24*math.Cos(2*hm*rad) + 0.32*math.Cos((3*hm+6)*rad) - 0.20*math.Cos((4*hm-63)*rad)
	sl := 1 + 0.015*sq(lm-50)/math.Sqrt(20+sq(lm-50))
	sc := 1 + 0.045*cm
	sh := 1 + 0.015*cm*t
	rt := -math.Sin(60*math.Exp(-sq((hm-275)/25))*rad) * 2 * math.Sqrt(pow7(cm)/(pow7(cm)+pow7(25)))
	return math.Sqrt(sq(dl/sl) + sq(dc/sc) + sq(dH/sh) + rt*dc/sc*dH/sh)
}

// average is the mean of several measured places.
func average(list []Lab) Lab {
	var m Lab
	if len(list) == 0 {
		return m
	}
	for _, x := range list {
		m.L += x.L
		m.A += x.A
		m.B += x.B
	}
	n := float64(len(list))
	return Lab{m.L / n, m.A / n, m.B / n}
}

// spread is the largest difference between any two measured places.
func spread(list []Lab, formula string) float64 {
	worst := 0.0
	for i := range list {
		for j := range list {
			if i != j {
				worst = max(worst, Compare(list[i], list[j], formula).DE)
			}
		}
	}
	return worst
}

// Effect is how the colour moves when one dye of a recipe is raised by 10 %.
type Effect struct {
	DL float64 `json:"dl"`
	DA float64 `json:"da"`
	DB float64 `json:"db"`
}

func (e Effect) known() bool { return e.DL != 0 || e.DA != 0 || e.DB != 0 }

// Advice is a calculated shade correction.
type Advice struct {
	Steps    []float64 // per dye: relative addition in % of the recipe amount
	Expected Lab
	DE       float64
	Possible bool // false when no addition brings the shade closer
	Large    bool // an addition is above 30 %, where the straight line is not reliable
}

// advise finds additions x >= 0 for up to five dyes that minimise the
// distance |sample + sum(effect x) - standard|. Dye cannot be taken out, so
// every subset of dyes is solved by least squares and the best solution
// without negative parts is used.
func advise(std, smp Lab, effects []Effect, formula string) Advice {
	want := [3]float64{std.L - smp.L, std.A - smp.A, std.B - smp.B}
	best, bestErr := make([]float64, len(effects)), sq(want[0])+sq(want[1])+sq(want[2])
	start := bestErr
	for set := 1; set < 1<<len(effects); set++ {
		var idx []int
		for i := range effects {
			if set&(1<<i) != 0 {
				idx = append(idx, i)
			}
		}
		if len(idx) > 3 {
			continue // three coordinates cannot fix more than three dyes
		}
		n := len(idx)
		m := make([][]float64, n)
		for r, i := range idx {
			m[r] = make([]float64, n+1)
			ei := vector(effects[i])
			for c, j := range idx {
				ej := vector(effects[j])
				m[r][c] = dot(ei, ej)
			}
			m[r][n] = dot(ei, want)
		}
		x, ok := solve(m)
		if !ok {
			continue
		}
		rest := want
		for r, i := range idx {
			if x[r] < 0 {
				ok = false
				break
			}
			for k, v := range vector(effects[i]) {
				rest[k] -= v * x[r]
			}
		}
		// A dye more must improve the result clearly to be worth weighing.
		if err := dot(rest, rest); ok && err < bestErr-1e-6 {
			bestErr = err
			best = make([]float64, len(effects))
			for r, i := range idx {
				best[i] = x[r]
			}
		}
	}
	out := Advice{Steps: make([]float64, len(effects)), Expected: smp, Possible: bestErr < start-1e-6}
	for i, x := range best {
		e := effects[i]
		out.Expected.L += e.DL * x
		out.Expected.A += e.DA * x
		out.Expected.B += e.DB * x
		out.Steps[i] = x * 10
		out.Large = out.Large || x > 3
	}
	out.DE = Compare(std, out.Expected, formula).DE
	return out
}

func vector(e Effect) [3]float64 { return [3]float64{e.DL, e.DA, e.DB} }

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// solve is Gaussian elimination with pivoting on an n x (n+1) matrix.
func solve(m [][]float64) ([]float64, bool) {
	n := len(m)
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		if math.Abs(m[p][c]) < 1e-9 {
			return nil, false
		}
		m[c], m[p] = m[p], m[c]
		for r := 0; r < n; r++ {
			if r == c {
				continue
			}
			f := m[r][c] / m[c][c]
			for k := c; k <= n; k++ {
				m[r][k] -= f * m[c][k]
			}
		}
	}
	x := make([]float64, n)
	for i := range x {
		x[i] = m[i][n] / m[i][i]
	}
	return x, true
}
