// Package botpanel wires admin control-plane screens for bot tenants via fastygo/panel.
package botpanel

import (
	"fmt"

	"github.com/fastygo/panel"
)

// Capability is a permission checked by admin panel pages.
type Capability string

const (
	CapTenantRead   Capability = "bot.tenant.read"
	CapTenantManage Capability = "bot.tenant.manage"
	CapLogicPublish Capability = "bot.logic.publish"
	CapMonitorLLM   Capability = "bot.monitor.llm"
)

// Principal is the operator identity with the capabilities it holds.
type Principal struct {
	Caps map[Capability]struct{}
}

// Has reports whether p holds capability cap.
func (p Principal) Has(cap Capability) bool {
	_, ok := p.Caps[cap]
	return ok
}

// NewAdminPanel builds the operator panel (not the end-user Telegram UX).
func NewAdminPanel() (*panel.Panel[Principal, Capability], error) {
	p, err := panel.NewPanel[Principal, Capability](panel.PanelOptions[Capability]{
		ID:       "bot-admin",
		Title:    "Bot Admin",
		BasePath: "/admin/bot",
		Icon:     "bot",
	})
	if err != nil {
		return nil, err
	}
	if err := p.AddPages(
		panel.Page[Capability]{
			ID:         "tenants",
			Kind:       panel.PageDashboard,
			Title:      "Tenants",
			Path:       "/admin/bot/tenants",
			Capability: CapTenantRead,
			Navigation: panel.MenuItem[Capability]{
				ID: "tenants", Label: "Tenants", Path: "/admin/bot/tenants", Order: 1,
			},
		},
		panel.Page[Capability]{
			ID:         "templates",
			Kind:       panel.PageCustom,
			Title:      "Templates",
			Path:       "/admin/bot/templates",
			Capability: CapTenantRead,
			Navigation: panel.MenuItem[Capability]{
				ID: "templates", Label: "Templates", Path: "/admin/bot/templates", Order: 2,
			},
		},
		panel.Page[Capability]{
			ID:         "llm-monitor",
			Kind:       panel.PageReport,
			Title:      "LLM Monitor",
			Path:       "/admin/bot/llm",
			Capability: CapMonitorLLM,
			Navigation: panel.MenuItem[Capability]{
				ID: "llm-monitor", Label: "LLM Monitor", Path: "/admin/bot/llm", Order: 3,
				Capability: CapMonitorLLM,
			},
		},
	); err != nil {
		return nil, fmt.Errorf("add pages: %w", err)
	}
	return p, nil
}
