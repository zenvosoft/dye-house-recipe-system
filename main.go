// Command dye-house-recipe-system repeats colour shades across dye lots:
// recipes, weighing by dye strength, colour measurement and corrections.
package main

import (
	"log"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/handlers"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/auth"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
	"zenvosoft.com/dye-house-recipe-system/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Dye House Recipe System",
		Tagline: "The same shade in every dye lot",
		Accent:  "#4338ca",
		Port:    8071,
		RoleNames: map[string]string{
			auth.Viewer:     "Viewer",
			auth.Operator:   "Dyer",
			auth.Supervisor: "Colour lead",
		},
		Nav: []web.NavItem{
			{Label: "Dye house today", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Dye lots", Path: "/batches", Role: auth.Viewer},
			{Label: "Shades and recipes", Path: "/shades", Role: auth.Viewer},
			{Label: "Dyes and chemicals", Path: "/materials", Role: auth.Viewer},
			{Label: "Programs", Path: "/programs", Role: auth.Viewer},
			{Label: "Machines", Path: "/machines", Role: auth.Viewer},
			{Label: "Compare colours", Path: "/compare", Role: auth.Viewer},
			{Label: "Reports", Path: "/reports", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	svc := domain.New(app.DB, app.Audit)
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
