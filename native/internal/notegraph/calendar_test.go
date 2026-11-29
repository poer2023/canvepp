package notegraph

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
)

func TestExtractDateKey(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"交稿时间：2026-06-03", "2026-06-03"},
		{"交稿时间：2026.6.3 16:45", "2026-06-03"},
		{"活动2024/2/29当天", "2024-02-29"},
		{"2026/12/31", "2026-12-31"},
		{"2026-02-29", ""},
		{"2026-04-31", ""},
		{"2026-00-01 2026-13-01 2026-2-100", ""},
		{"1900-01-01 2100-01-01", ""},
		{"2026-02-30；改期 2026/3/2", "2026-03-02"},
		{"sku2026-06-03", ""},
	} {
		t.Run(tc.text, func(t *testing.T) {
			if got := ExtractDateKey(tc.text); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractDateEntriesUsesDocumentBlocks(t *testing.T) {
	note := Note{ID: "launch", Color: "mint", Doc: notedoc.Doc{Blocks: []notedoc.Block{
		{Kind: notedoc.Heading, Runs: []notedoc.Run{{Text: "2026-"}, {Text: "10-9", Marks: notedoc.Bold}}},
		{Kind: notedoc.Bullet, Runs: []notedoc.Run{{Text: "查收 [[版式]]", Highlight: notedoc.HighlightSky}}},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "确认尺寸"}}},
		{Kind: notedoc.Image, Image: &notedoc.ImageAttrs{Alt: "2026-10-08", Src: "note-asset:test.png"}},
		{Kind: notedoc.Task, Checked: true, Runs: []notedoc.Run{{Text: "附件", Link: "file-ref:file_2026-10-07"}}},
		{},
		{Kind: notedoc.Bullet, Runs: []notedoc.Run{{Text: "无日期"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "物料：首发海报"}}},
		{},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "交稿时间: 2026/10/12 16:45"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "演示视频"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "交稿时间：2026.11.15"}}},
		{Kind: notedoc.Paragraph, Runs: []notedoc.Run{{Text: "复审 2026-12-28"}}},
	}}}
	entries := ExtractDateEntries(note)
	want := []struct {
		line        int
		date, label string
	}{
		{2, "2026-10-09", "查收 版式"},
		{3, "2026-10-09", "确认尺寸"},
		{5, "2026-10-09", "附件"},
		{10, "2026-10-12", "首发海报 16:45 交稿"},
		{12, "2026-11-15", "演示视频 交稿"},
		{13, "2026-12-28", "复审"},
	}
	if len(entries) != len(want) {
		t.Fatalf("got %+v", entries)
	}
	for i, entry := range entries {
		w := want[i]
		if entry.LineNumber != w.line || entry.DateKey != w.date || entry.Label != w.label ||
			entry.NoteID != note.ID || entry.Color != note.Color || entry.NoteTitle != "2026-10-9" {
			t.Errorf("entry %d = %+v, want %+v", i, entry, w)
		}
	}
	if entries[0].ID != "launch:2026-10-09:1" {
		t.Errorf("unexpected entry ID %q", entries[0].ID)
	}
}

func TestBuildCalendarEntriesOrderAndLabelLength(t *testing.T) {
	notes := []Note{
		{ID: "z", Title: "Z", Doc: notedoc.FromPlainText("2026-6-3 " + strings.Repeat("字🚀", 24))},
		{ID: "a", Title: "A", Doc: notedoc.FromPlainText("2026-6-3 第一项\n2026-6-2 更早\n2026-6-3 第二项")},
	}
	entries := BuildCalendarEntries(notes)
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	want := []string{"a:2026-06-02:1", "a:2026-06-03:0", "a:2026-06-03:2", "z:2026-06-03:0"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("got %v, want %v", ids, want)
	}
	label := entries[3].Label
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) != 42 || !strings.HasSuffix(label, "…") {
		t.Fatalf("bad truncated label %q", label)
	}
}

func TestBuildCalendarViewDays(t *testing.T) {
	shanghai := time.FixedZone("Shanghai", 8*60*60)
	month := time.Date(2026, time.June, 18, 16, 45, 0, 0, shanghai)
	today := time.Date(2026, time.June, 30, 16, 1, 0, 0, time.UTC)
	active := "2026-07-01"
	entries := []CalendarEntry{{ID: "one", DateKey: active}, {ID: "two", DateKey: active}}

	grid := BuildCalendarViewDays(month, active, CalendarViewMonth, entries, today)
	if len(grid) != 42 || grid[0].DateKey != "2026-06-01" || grid[41].DateKey != "2026-07-12" ||
		!grid[29].InMonth || grid[30].InMonth || !grid[30].IsToday || !grid[30].IsActive ||
		grid[30].DayLabel != "1" || !reflect.DeepEqual(grid[30].Entries, entries) {
		t.Fatalf("unexpected month grid around July 1: %+v", grid[28:32])
	}
	week := BuildCalendarViewDays(month, active, CalendarViewWeek, entries, today)
	if len(week) != 7 || week[0].DateKey != "2026-06-29" || week[6].DateKey != "2026-07-05" ||
		week[0].InMonth || !week[2].InMonth || !week[2].IsActive {
		t.Fatalf("unexpected week grid: %+v", week)
	}
	day := BuildCalendarViewDays(month, active, CalendarViewDay, entries, today)
	if len(day) != 1 || day[0].Date.Location() != shanghai || day[0].Date.Hour() != 0 ||
		day[0].DateKey != active || !day[0].IsToday || !day[0].IsActive || !day[0].InMonth {
		t.Fatalf("unexpected day grid: %+v", day)
	}

	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	month = month.In(newYork)
	week = BuildCalendarViewDays(month, "2026-03-08", CalendarViewWeek, nil, today)
	if week[0].DateKey != "2026-03-02" || week[6].DateKey != "2026-03-08" || week[6].Date.Hour() != 0 {
		t.Fatalf("unexpected DST week: %+v", week)
	}
	grid = BuildCalendarViewDays(time.Date(2026, time.March, 1, 0, 0, 0, 0, newYork), "", CalendarViewMonth, nil, today)
	if grid[0].DateKey != "2026-02-23" || grid[41].DateKey != "2026-04-05" || grid[14].Date.Hour() != 0 {
		t.Fatalf("unexpected DST month: %+v", grid)
	}
	day = BuildCalendarViewDays(month, "2026-02-30", CalendarViewDay, nil, today)
	if day[0].DateKey != DateKey(month) || day[0].IsActive {
		t.Fatalf("invalid active day fallback: %+v", day)
	}
}
