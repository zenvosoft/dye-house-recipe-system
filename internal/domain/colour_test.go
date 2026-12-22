package domain

import (
	"math"
	"testing"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if math.Abs(got-want) > within {
		t.Errorf("%s = %.5f, want %.5f", what, got, want)
	}
}

// Test pairs published by Sharma, Wu and Dalal for CIEDE2000.
func TestDelta2000(t *testing.T) {
	for _, x := range []struct {
		a, b Lab
		want float64
	}{
		{Lab{50, 2.6772, -79.7751}, Lab{50, 0, -82.7485}, 2.0425},
		{Lab{50, -1.3802, -84.2814}, Lab{50, 0, -82.7485}, 1.0000},
		{Lab{50, 0, 0}, Lab{50, -1, 2}, 2.3669},
		{Lab{50, 2.5, 0}, Lab{73, 25, -18}, 27.1492},
		{Lab{60.2574, -34.0099, 36.2677}, Lab{60.4626, -34.1751, 39.4387}, 1.2644},
		{Lab{2.0776, 0.0795, -1.1350}, Lab{0.9033, -0.0636, -0.5514}, 0.9082},
	} {
		near(t, "dE2000", Compare(x.a, x.b, DE2000).DE, x.want, 0.0001)
	}
}

// Checked by hand from the published equations.
func TestDeltaCMC(t *testing.T) {
	std := Lab{50, 0, 0} // grey: SC = SH = 0.638, SL = 0.040975*50/1.8825
	sl := 0.040975 * 50 / 1.8825
	near(t, "lightness only", Compare(std, Lab{51, 0, 0}, CMC21).DE, 1/(2*sl), 1e-9)
	near(t, "chroma only", Compare(std, Lab{50, 1, 0}, CMC21).DE, 1/0.638, 1e-9)
	near(t, "very dark", Compare(Lab{10, 0, 0}, Lab{11, 0, 0}, CMC21).DE, 1/(2*0.511), 1e-9)
}

func TestDirection(t *testing.T) {
	d := Compare(Lab{40, 30, 10}, Lab{38.5, 31, 10.1}, DE76)
	near(t, "dE", d.DE, math.Sqrt(1.5*1.5+1+0.01), 1e-9)
	if d.Words != "darker, brighter, redder" {
		t.Errorf("words = %q", d.Words)
	}
	if h := Compare(Lab{50, 30, 0}, Lab{50, 29.9, -2}, DE76).DH; h >= 0 {
		t.Errorf("hue difference should be negative, got %v", h)
	}
	if hex := (Lab{100, 0, 0}).Hex(); hex != "#ffffff" {
		t.Errorf("white = %s", hex)
	}
}

func TestAdvice(t *testing.T) {
	yellow, red, blue := Effect{-0.2, 0.3, 1.2}, Effect{-0.8, 1.1, 0.1}, Effect{-1.0, -0.5, -1.0}
	std, smp := Lab{45, 10, 5}, Lab{46.5, 9.4, 5.35}
	// The sample misses 5 % red and 11 % blue.
	smp = Lab{std.L - red.DL*0.5 - blue.DL*1.1, std.A - red.DA*0.5 - blue.DA*1.1, std.B - red.DB*0.5 - blue.DB*1.1}
	a := advise(std, smp, []Effect{yellow, red, blue}, CMC21)
	near(t, "yellow", a.Steps[0], 0, 1e-6)
	near(t, "red", a.Steps[1], 5, 1e-6)
	near(t, "blue", a.Steps[2], 11, 1e-6)
	near(t, "left", a.DE, 0, 1e-6)

	// Too deep already: no addition can help.
	if a = advise(std, Lab{42, 10, 5}, []Effect{{-1, 0, 0}}, CMC21); a.Possible || a.Steps[0] != 0 {
		t.Errorf("advice for a dark sample = %+v", a)
	}
}
