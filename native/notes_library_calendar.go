package main

import (
	"fmt"
	"time"

	"canvepp/native/internal/notegraph"
	ui "canvepp/native/internal/nsview"
)

type noteLibraryCalendarState struct {
	view        notegraph.CalendarView
	date, month time.Time
	focus       string
}

var noteCalendarViews = [...]struct {
	view  notegraph.CalendarView
	title string
}{{notegraph.CalendarViewMonth, "月"}, {notegraph.CalendarViewWeek, "周"}, {notegraph.CalendarViewDay, "日"}}

func (s *noteLibraryCalendarState) open(now time.Time) {
	if s.date.IsZero() {
		s.goTo(now)
	}
	if s.view == "" {
		s.view = notegraph.CalendarViewMonth
	}
}

func (s *noteLibraryCalendarState) goTo(date time.Time) {
	s.date, s.month = date, date
}

func (s *noteLibraryCalendarState) page(delta int) {
	switch s.view {
	case notegraph.CalendarViewMonth:
		year, month, _ := s.month.Date()
		day := s.date.Day()
		start := time.Date(year, month+time.Month(delta), 1, 0, 0, 0, 0, s.date.Location())
		last := start.AddDate(0, 1, -1).Day()
		s.goTo(start.AddDate(0, 0, min(day, last)-1))
	case notegraph.CalendarViewWeek:
		s.goTo(s.date.AddDate(0, 0, 7*delta))
	case notegraph.CalendarViewDay:
		s.goTo(s.date.AddDate(0, 0, delta))
	}
}

func (s *noteLibraryCalendarState) arrow(key ui.Key) bool {
	var delta int
	switch key {
	case ui.KeyLeft:
		delta = -1
	case ui.KeyRight:
		delta = 1
	case ui.KeyUp:
		delta = -7
	case ui.KeyDown:
		delta = 7
	default:
		return false
	}
	if s.view == notegraph.CalendarViewDay && (key == ui.KeyUp || key == ui.KeyDown) {
		delta /= 7
	}
	s.goTo(s.date.AddDate(0, 0, delta))
	s.focus = notegraph.DateKey(s.date)
	return true
}

func (a *desktop) noteLibraryCalendarView(c *ui.Context) {
	state := &a.notesLibrary.calendar
	now := time.Now()
	state.open(now)
	days := notegraph.BuildCalendarViewDays(state.month, notegraph.DateKey(state.date), state.view, a.notesLibrary.datedNotes().entries, now)
	columns := 7
	if state.view == notegraph.CalendarViewDay {
		columns = 1
	}
	title := state.month.Format("2006 年 1 月")
	switch state.view {
	case notegraph.CalendarViewWeek:
		title = days[0].Date.Format("1 月 2 日") + " – " + days[len(days)-1].Date.Format("1 月 2 日")
	case notegraph.CalendarViewDay:
		title = state.date.Format("2006 年 1 月 2 日")
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Children(func() {
		fittingLabel(c, title, 13, 500).TextColor(t.Text).Grow(1)
		for _, v := range noteCalendarViews {
			button := ui.ButtonBase(c.Key(v.view)).Size(24, 26).Radius(5).
				Label(v.title + "视图").Selected(state.view == v.view)
			bg := ui.Transparent
			if state.view == v.view {
				bg = t.SurfaceHover
			}
			feedback(c, button, bg, t.Text).Children(func() {
				ui.Text(c, v.title).FontSize(12)
			}).OnClick(func() {
				state.view = v.view
				state.goTo(state.date)
			})
		}
		iconButton(c, "back", "上一页日历", func() { state.page(-1) })
		iconButton(c, "calendar", "回到今天", func() { state.goTo(time.Now()) })
		iconButton(c, "forward", "下一页日历", func() { state.page(1) })
	})
	if columns == 7 {
		ui.Row(c).FillWidth().Height(21).Children(func() {
			for _, name := range []string{"一", "二", "三", "四", "五", "六", "日"} {
				ui.Box(c).Grow(1).Basis(0).Center().Children(func() {
					ui.Text(c, name).FontSize(11).TextColor(t.TextMuted)
				})
			}
		})
	}
	thinScroll(ui.Scroll(c.Key(state.view)), nil).Label("便签日历日期").Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c.Key("calendar-grid")).FillWidth().Shrink(0).
			BorderWidth(0, 0, 1, 1).BorderColor(t.Border).Children(func() {
			for i := 0; i < len(days); i += columns {
				ui.Row(c.Key(days[i].DateKey)).FillWidth().Shrink(0).Children(func() {
					for _, day := range days[i:min(i+columns, len(days))] {
						a.noteLibraryCalendarDay(c, day, state)
					}
				})
			}
		})
	})
}

func calendarDayNotes(entries []notegraph.CalendarEntry) []notegraph.CalendarEntry {
	if len(entries) < 2 {
		return entries
	}
	notes := make([]notegraph.CalendarEntry, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !seen[entry.NoteID] {
			seen[entry.NoteID] = true
			notes = append(notes, entry)
		}
	}
	return notes
}

func (a *desktop) noteLibraryCalendarDay(c *ui.Context, day notegraph.CalendarDay, state *noteLibraryCalendarState) {
	t := c.Theme()
	cell := ui.Box(c.Key(day.DateKey)).Grow(1).Basis(0).MinWidth(0).
		BorderWidth(1, 1, 0, 0).BorderColor(t.Border)
	if state.view == notegraph.CalendarViewMonth {
		cell.Height(73)
	} else if state.view == notegraph.CalendarViewWeek {
		cell.Height(112)
	} else {
		cell.MinHeight(148)
	}
	cell.Children(func() {
		entries := calendarDayNotes(day.Entries)
		count := len(entries)
		label := fmt.Sprintf("%s，%d 条便签", day.Date.Format("2006 年 1 月 2 日"), count)
		color := ui.Transparent
		if day.IsActive {
			color = t.SurfaceHover
		}
		date := ui.ButtonBase(c.Key("date")).Absolute().Fill().Label(label).Selected(day.IsActive).Cursor(ui.CursorDefault)
		feedback(c, date, color, t.Text).OnClick(func() { state.date = day.Date }).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					if ev.Clicks == 2 {
						a.leaveNotesLibrary(func() {
							state.date = day.Date
							a.insertLibraryNote(NoteContent{Body: day.DateKey, Color: a.notes.color})
						})
					}
					return true
				}
				return ev.Kind == ui.InputKeyDown && ev.Mods == 0 && state.arrow(ev.Key)
			})
		if state.focus == day.DateKey {
			state.focus = ""
			if date.Mounted() {
				handle := ui.Local(date, "date-focus", func() ui.Handle { return ui.Handle{} })
				date.Bind(handle)
				handle.FocusAfterUpdate()
			} else {
				date.AutoFocus()
			}
		}

		ui.Column(c).FillWidth().Padding(2, 3, 3).PassThrough().Children(func() {
			ink := t.Text
			if !day.InMonth {
				ink = t.TextMuted
			}
			if day.IsToday {
				ink = t.Accent
			}
			ui.Text(c, day.DayLabel).FontSize(11).FontWeight(500).Height(16).TextColor(ink).PassThrough()
			limit := count
			if state.view == notegraph.CalendarViewMonth {
				limit = min(count, 2)
			} else if state.view == notegraph.CalendarViewWeek {
				limit = min(count, 4)
			}
			for _, entry := range entries[:limit] {
				title := entry.NoteTitle
				if title == "" {
					title = "未命名便签"
				}
				button := ui.ButtonBase(c.Key(entry.ID)).FillWidth().Height(17).Padding(0, 2).
					Radius(3).Gap(3).Justify(ui.Start).Label(title).Description(entry.Label)
				feedback(c, commandHint(c, button, title), ui.Transparent, t.Text).Children(func() {
					a.noteLibrarySwatch(c, entry.Color, 6)
					ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontSize(11)
				}).OnClick(func() {
					state.date = day.Date
					a.selectLibraryNote(entry.NoteID, false)
				})
			}
			if limit < count {
				more := fmt.Sprintf("还有 %d 条", count-limit)
				button := ui.ButtonBase(c.Key("more")).FillWidth().Height(17).Radius(3).Label(label + "，" + more)
				feedback(c, button, ui.Transparent, t.TextMuted).Children(func() {
					ui.Text(c, more).SingleLine().FontSize(10)
				}).Menu(func(m *ui.Menu) {
					for _, entry := range entries[limit:] {
						title := entry.NoteTitle
						if title == "" {
							title = "未命名便签"
						}
						if m.Item(title).Chosen() {
							state.date = day.Date
							a.selectLibraryNote(entry.NoteID, false)
						}
					}
				})
			}
		})
	})
}
