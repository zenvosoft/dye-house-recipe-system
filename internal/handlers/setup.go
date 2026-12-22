package handlers

import (
	"fmt"
	"strings"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
)

var kinds = []web.Option{{Value: domain.Dye, Label: "Dye"}, {Value: domain.Auxiliary, Label: "Chemical or auxiliary"}}

func (s *server) materialList(c *web.Ctx) error {
	d := struct {
		Q, Kind string
		Kinds   []web.Option
		Rows    []domain.MaterialRow
		Pager   web.Pager
	}{Q: c.Query("q"), Kind: c.Query("kind"), Kinds: kinds}
	list, err := s.svc.Materials(d.Q, d.Kind)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 30)
	return c.Render("materials", "Dyes and chemicals", d)
}

type materialForm struct {
	F       *web.Form
	Kinds   []web.Option
	Classes []web.Option
	New     bool
}

func (s *server) materialNew(c *web.Ctx) error {
	return c.Render("material_form", "Add material", materialForm{web.NewForm(map[string]string{"kind": domain.Dye}), kinds, options(domain.DyeClasses), true})
}

func (s *server) materialEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.MaterialDetail(id)
	if err != nil {
		return err
	}
	m := v.Material
	f := web.NewForm(map[string]string{"code": m.Code, "name": m.Name, "kind": m.Kind, "class": m.Class, "price": web.FormatFloat(m.Price), "active": web.Checked(m.Active)})
	return c.Render("material_form", "Edit material", materialForm{f, kinds, options(domain.DyeClasses), false})
}

func (s *server) materialSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	m := domain.Material{Code: f.Text("code", "Code", 30, true), Name: f.Text("name", "Name", 80, true), Kind: f.Choice("kind", "Kind", kinds, true),
		Class: f.Choice("class", "Class", options(domain.DyeClasses), false), Price: f.Float("price", "Price", 0, 1e6, true), Active: f.Bool("active")}
	m.ID = id
	if f.OK() {
		saved, err := s.svc.SaveMaterial(c.Actor(), m)
		if err == nil {
			return c.Redirect(path("materials", saved), "ok", "Material saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("material_form", "Material", materialForm{f, kinds, options(domain.DyeClasses), id == 0})
}

type materialPage struct {
	domain.MaterialView
	F      *web.Form
	States []web.Option
}

func (s *server) materialPage(c *web.Ctx, f *web.Form) (materialPage, error) {
	d := materialPage{F: f, States: []web.Option{{Value: domain.LotGood, Label: "Approved"}, {Value: domain.LotBlocked, Label: "Blocked"}, {Value: domain.LotWaiting, Label: "Waiting"}}}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	d.MaterialView, err = s.svc.MaterialDetail(id)
	return d, err
}

func (s *server) materialShow(c *web.Ctx) error {
	d, err := s.materialPage(c, web.NewForm(nil))
	if err != nil {
		return err
	}
	return c.Render("material", d.Material.Label(), d)
}

func (s *server) lotReceive(c *web.Ctx) error {
	d, err := s.materialPage(c, c.Form())
	if err != nil {
		return err
	}
	f := d.F
	l := domain.StockLot{MaterialID: d.Material.ID, Lot: f.Text("lot", "Lot", 40, true), Received: f.Float("received", "Weight", 0.001, 1e5, true), Expires: f.Date("expires", "Use until", false)}
	if f.OK() {
		err := s.svc.ReceiveLot(c.Actor(), l)
		if err == nil {
			return c.Redirect(path("materials", d.Material.ID), "ok", "Lot received. It can be weighed after the laboratory has approved its strength.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("material", d.Material.Label(), d)
}

func (s *server) lotJudge(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	strength := f.Float("strength", "Strength", 10, 400, true)
	state := f.Choice("state", "State", []web.Option{{Value: domain.LotGood}, {Value: domain.LotBlocked}, {Value: domain.LotWaiting}}, true)
	note := f.Text("note", "Note", 200, false)
	if !f.OK() {
		return firstError(f)
	}
	m, err := s.svc.JudgeLot(c.Actor(), id, strength, state, note)
	if err != nil {
		return err
	}
	return c.Redirect(path("materials", m), "ok", "Lot saved.")
}

func (s *server) lotCount(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	left := f.Float("left", "Counted weight", 0, 1e5, true)
	if !f.OK() {
		return firstError(f)
	}
	m, err := s.svc.CountLot(c.Actor(), id, left)
	if err != nil {
		return err
	}
	return c.Redirect(path("materials", m), "ok", "Stock corrected.")
}

const programSteps = 10

func (s *server) programList(c *web.Ctx) error {
	list, err := s.svc.Programs(false)
	if err != nil {
		return err
	}
	return c.Render("programs", "Programs", list)
}

// curve is the drawing of a temperature program.
type curve struct {
	Line    string
	Doses   []mark
	X, Y    []mark
	Minutes float64
}

type mark struct {
	P, Q float64
	Text string
}

func newCurve(p domain.Program) curve {
	const left, top, width, height = 44.0, 24.0, 700.0, 170.0
	total := max(p.Minutes(), 1)
	hi := 60.0
	for _, k := range p.Curve() {
		hi = max(hi, k.Temp)
	}
	hi = float64(int(hi/20)+1) * 20
	x := func(m float64) float64 { return left + m/total*width }
	y := func(t float64) float64 { return top + (1-max(t, 0)/hi)*height }
	c := curve{Minutes: p.Minutes()}
	var line strings.Builder
	for _, k := range p.Curve() {
		fmt.Fprintf(&line, "%.1f,%.1f ", x(k.Min), y(k.Temp))
	}
	c.Line = line.String()
	for t := 0.0; t <= hi; t += 20 {
		c.Y = append(c.Y, mark{P: y(t), Text: domain.Num(t)})
	}
	step := 10.0
	for total/step > 8 {
		step += 10
	}
	for m := 0.0; m <= total; m += step {
		c.X = append(c.X, mark{P: x(m), Text: domain.Num(m)})
	}
	temp := p.StartT
	for i, st := range p.Steps {
		if st.Dose > 0 {
			c.Doses = append(c.Doses, mark{P: x(p.StepStart(i)), Q: y(temp), Text: fmt.Sprint(st.Dose)})
		}
		temp = st.Temp
	}
	return c
}

func (s *server) programShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	p, err := s.svc.Program(id)
	if err != nil {
		return err
	}
	return c.Render("program", p.Label(), struct {
		P     domain.Program
		Curve curve
	}{p, newCurve(p)})
}

type stepRow struct {
	N                            int
	Name, Temp, Rate, Hold, Dose string
	Problem                      string
}

type programForm struct {
	F     *web.Form
	Steps []stepRow
	New   bool
}

func programPage(f *web.Form, fresh bool) programForm {
	d := programForm{F: f, New: fresh}
	for n := 1; n <= programSteps; n++ {
		r := stepRow{N: n}
		for name, dst := range map[string]*string{"name": &r.Name, "temp": &r.Temp, "rate": &r.Rate, "hold": &r.Hold, "dose": &r.Dose} {
			key := fmt.Sprintf("step_%s_%d", name, n)
			*dst = f.Get(key)
			if m := f.Errors[key]; m != "" {
				r.Problem = m
			}
		}
		d.Steps = append(d.Steps, r)
	}
	return d
}

func (s *server) programNew(c *web.Ctx) error {
	return c.Render("program_form", "Add program", programPage(web.NewForm(map[string]string{"start_t": "25", "step_dose_1": "1"}), true))
}

func (s *server) programEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	p, err := s.svc.Program(id)
	if err != nil {
		return err
	}
	v := map[string]string{"code": p.Code, "name": p.Name, "start_t": web.FormatFloat(p.StartT), "active": web.Checked(p.Active)}
	for i, x := range p.Steps {
		key := func(k string) string { return fmt.Sprintf("step_%s_%d", k, i+1) }
		v[key("name")], v[key("temp")], v[key("rate")], v[key("hold")] = x.Name, web.FormatFloat(x.Temp), blank(x.Rate), blank(x.Hold)
		if x.Dose > 0 {
			v[key("dose")] = fmt.Sprint(x.Dose)
		}
	}
	return c.Render("program_form", "Edit program", programPage(web.NewForm(v), false))
}

func (s *server) programSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	p := domain.Program{Code: f.Text("code", "Code", 30, true), Name: f.Text("name", "Name", 80, true), StartT: f.Float("start_t", "Start temperature", 0, 150, true), Active: f.Bool("active")}
	p.ID = id
	for n := 1; n <= programSteps; n++ {
		key := func(k string) string { return fmt.Sprintf("step_%s_%d", k, n) }
		if f.Get(key("name")) == "" {
			if f.Get(key("temp"))+f.Get(key("hold")) != "" {
				f.Fail(key("name"), fmt.Sprintf("Step %d has no name.", n))
			}
			continue
		}
		label := fmt.Sprintf("Step %d: ", n)
		p.Steps = append(p.Steps, domain.Step{Name: f.Text(key("name"), label+"name", 40, true), Temp: f.Float(key("temp"), label+"temperature", 0, 150, true),
			Rate: f.Float(key("rate"), label+"rate", 0.1, 20, false), Hold: f.Float(key("hold"), label+"holding time", 0, 1440, false), Dose: int(f.Int(key("dose"), label+"dosing stage", 1, 9, false))})
	}
	if f.OK() {
		saved, err := s.svc.SaveProgram(c.Actor(), p)
		if err == nil {
			return c.Redirect(path("programs", saved), "ok", "Program saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("program_form", "Program", programPage(f, id == 0))
}

func (s *server) machineList(c *web.Ctx) error {
	list, err := s.svc.Machines(false)
	if err != nil {
		return err
	}
	return c.Render("machines", "Machines", list)
}

type machineForm struct {
	F   *web.Form
	New bool
}

func (s *server) machineNew(c *web.Ctx) error {
	return c.Render("machine_form", "Add machine", machineForm{web.NewForm(map[string]string{"factor": "100"}), true})
}

func (s *server) machineEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	m, err := s.svc.Machine(id)
	if err != nil {
		return err
	}
	n := web.FormatFloat
	return c.Render("machine_form", "Edit machine", machineForm{web.NewForm(map[string]string{"code": m.Code, "name": m.Name, "kg_min": n(m.KgMin), "kg_max": n(m.KgMax),
		"l_min": n(m.LMin), "l_max": n(m.LMax), "factor": n(m.Factor), "active": web.Checked(m.Active)}), false})
}

func (s *server) machineSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	m := domain.Machine{Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 60, false), KgMin: f.Float("kg_min", "Smallest load", 0, 5000, true),
		KgMax: f.Float("kg_max", "Largest load", 0.1, 5000, true), LMin: f.Float("l_min", "Smallest liquor volume", 0, 50000, true),
		LMax: f.Float("l_max", "Largest liquor volume", 0.1, 50000, true), Factor: f.Float("factor", "Dye factor", 50, 150, true), Active: f.Bool("active")}
	m.ID = id
	if f.OK() {
		err := s.svc.SaveMachine(c.Actor(), m)
		if err == nil {
			return c.Redirect("/machines", "ok", "Machine saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("machine_form", "Machine", machineForm{f, id == 0})
}

func (s *server) machineClean(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := s.svc.CleanMachine(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect("/machines", "ok", "Cleaning recorded.")
}
