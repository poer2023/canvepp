package nsview

import "github.com/nsgo-dev/nsgo/core"

// DesktopScope attaches native services to the window owning this surface.
func (c *Context) DesktopScope() *core.Scope { return c.surface.scope }

// HasChoice reports whether the native menu is replaying a selected action.
func (m *Menu) HasChoice() bool { return len(m.choose) != 0 }

// Invalidate schedules the surface containing the element.
func (e Element) Invalidate() { e.context.Invalidate() }

// ParentElement returns the current layout parent.
func (c *Context) ParentElement() Element { return *c.parent }
