package domain

import "testing"

func TestWeights(t *testing.T) {
	b := Batch{Kg: 100, Ratio: 8}
	near(t, "dye", baseGrams(b, 2.8, PerWeight, 97), 2716, 1e-9)
	near(t, "salt", baseGrams(b, 60, PerLitre, 100), 48000, 1e-9)
	near(t, "strong lot", forStrength(2716, 104), 2611.538, 1e-9)
	near(t, "weak lot", forStrength(2716, 95), 2858.947, 1e-9)
	near(t, "no strength", forStrength(2716, 0), 0, 0)
}

func TestProgramMinutes(t *testing.T) {
	p := Program{StartT: 25, Steps: []Step{{Temp: 60, Rate: 1.5, Hold: 30}, {Temp: 60, Hold: 60}, {Temp: 40, Rate: 2}}}
	near(t, "minutes", p.Minutes(), 35/1.5+30+60+10, 1e-9)
	near(t, "start of step 2", p.StepStart(1), 35/1.5+30, 1e-9)
	near(t, "empty program", Program{StartT: 25}.Minutes(), 0, 0)
}

func TestRepeat(t *testing.T) {
	sh := Shade{Std: Lab{50, 10, 10}, Formula: DE76}
	lot := func(l float64, state string) LotResult {
		return LotResult{Has: true, Batch: Batch{State: state}, M: Measurement{Mean: Lab{l, 10, 10}}}
	}
	r := repeat(sh, []LotResult{lot(51, Released), lot(53, Released), lot(90, Rejected)})
	near(t, "offset", r.Bias, 2, 1e-9)
	near(t, "scatter", r.MCDM, 1, 1e-9)
	near(t, "range", r.Range, 2, 1e-9)
	if r = repeat(sh, nil); r.N != 0 || r.MCDM != 0 {
		t.Errorf("no lots: %+v", r)
	}
}
