// Package notegraph builds calendar entries and lays out relationships from
// sticky note documents. It works in civil dates and view-independent coordinates.
package notegraph

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"canvepp/native/internal/notedoc"
)

// Note is the document and metadata used by the calendar and graph.
type Note struct {
	ID, Title, Color string
	UpdatedAt        time.Time
	Doc              notedoc.Doc
}

const dateLayout = "2006-01-02"

// DateKey formats a civil day in the supplied time's location.
func DateKey(date time.Time) string { return date.Format(dateLayout) }

// DateFromKey parses a civil day at midnight in loc, or UTC when loc is nil.
func DateFromKey(key string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	return time.ParseInLocation(dateLayout, key, loc)
}

type CalendarEntry struct {
	ID, NoteID, NoteTitle, Color, DateKey string
	LineNumber                            int // One-based document block number.
	Label                                 string
}

type CalendarView string

const (
	CalendarViewMonth CalendarView = "month"
	CalendarViewWeek  CalendarView = "week"
	CalendarViewDay   CalendarView = "day"
)

type CalendarDay struct {
	Date                       time.Time
	DateKey, DayLabel          string
	InMonth, IsToday, IsActive bool
	Entries                    []CalendarEntry
}

var (
	datePattern = regexp.MustCompile(`\b(20[0-9]{2})[-/.](0?[1-9]|1[0-2])[-/.](0?[1-9]|[12][0-9]|3[01])\b`)
	timePattern = regexp.MustCompile(`\b(?:[01][0-9]|2[0-3]):[0-5][0-9]\b`)
)

// ExtractDateKey returns the first valid date in plain text. An empty string
// indicates that the text contains no date.
func ExtractDateKey(text string) string {
	for _, parts := range datePattern.FindAllStringSubmatch(text, -1) {
		if key := dateFromMatch(parts); key != "" {
			return key
		}
	}
	return ""
}

func dateFromMatch(parts []string) string {
	year, _ := strconv.Atoi(parts[1])
	month, _ := strconv.Atoi(parts[2])
	day, _ := strconv.Atoi(parts[3])
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if int(date.Month()) != month || date.Day() != day {
		return ""
	}
	return DateKey(date)
}

func normalizeCalendarLabel(line string, removeDates bool) string {
	if removeDates {
		line = datePattern.ReplaceAllStringFunc(line, func(match string) string {
			if ExtractDateKey(match) != "" {
				return ""
			}
			return match
		})
	}
	// Inline styles and link destinations have already been handled by notedoc.
	line = strings.ReplaceAll(strings.ReplaceAll(line, "[[", ""), "]]", "")
	return strings.Join(strings.Fields(line), " ")
}

func afterLabel(line, label string) (string, bool) {
	rest, ok := strings.CutPrefix(line, label)
	if !ok {
		return "", false
	}
	for _, colon := range []string{":", "："} {
		if text, ok := strings.CutPrefix(rest, colon); ok {
			return strings.TrimSpace(text), true
		}
	}
	return "", false
}

// DisplayTitle returns the explicit title or the first nonempty text block.
func (note Note) DisplayTitle() string {
	if title := strings.TrimSpace(note.Title); title != "" {
		return title
	}
	for _, block := range note.Doc.Blocks {
		if block.Kind == notedoc.Image {
			continue
		}
		if title := strings.TrimSpace(block.PlainText()); title != "" {
			return title
		}
	}
	return ""
}

// ExtractDateEntries reads dates from visible block text. A date carries over
// to subsequent list blocks until an empty line. A material label can carry
// across empty lines to its delivery date.
func ExtractDateEntries(note Note) []CalendarEntry {
	var entries []CalendarEntry
	title := note.DisplayTitle()
	var activeDate, previousLine, pendingMaterial string
	for i, block := range note.Doc.Blocks {
		if block.Kind == notedoc.Image {
			continue
		}
		line := strings.TrimSpace(block.PlainText())
		if line == "" {
			activeDate, previousLine = "", ""
			continue
		}
		if _, ok := afterLabel(line, "物料"); ok {
			pendingMaterial = line
		}
		explicitDate := ExtractDateKey(line)
		key := explicitDate
		if explicitDate != "" {
			activeDate = explicitDate
		} else if block.Kind == notedoc.Bullet || block.Kind == notedoc.Ordered || block.Kind == notedoc.Task {
			key = activeDate
		}
		if key == "" {
			previousLine = line
			continue
		}
		label := normalizeCalendarLabel(line, explicitDate != "")
		_, delivery := afterLabel(line, "交稿时间")
		if explicitDate != "" && delivery && (pendingMaterial != "" || previousLine != "") {
			material := cmp.Or(pendingMaterial, previousLine)
			material = normalizeCalendarLabel(material, false)
			if trimmed, ok := afterLabel(material, "物料"); ok {
				material = trimmed
			}
			label = strings.TrimSpace(material+" "+timePattern.FindString(line)) + " 交稿"
			label = strings.TrimSpace(label)
			pendingMaterial = ""
		}
		if label != "" || block.Kind != notedoc.Heading {
			entries = append(entries, CalendarEntry{
				ID: fmt.Sprintf("%s:%s:%d", note.ID, key, i), NoteID: note.ID,
				NoteTitle: title, Color: note.Color, DateKey: key, LineNumber: i + 1,
				Label: shortCalendarLabel(cmp.Or(label, title)),
			})
		}
		if !delivery {
			previousLine = line
		}
	}
	return entries
}

func shortCalendarLabel(label string) string {
	const maxRunes = 42
	n, end := 0, 0
	for i := range label {
		switch n {
		case maxRunes - 1:
			end = i
		case maxRunes:
			return label[:end] + "…"
		}
		n++
	}
	return label
}

// BuildCalendarEntries orders entries by date, title and line. Equal entries
// keep the input note order.
func BuildCalendarEntries(notes []Note) []CalendarEntry {
	var entries []CalendarEntry
	for _, note := range notes {
		entries = append(entries, ExtractDateEntries(note)...)
	}
	slices.SortStableFunc(entries, func(a, b CalendarEntry) int {
		return cmp.Or(cmp.Compare(a.DateKey, b.DateKey), cmp.Compare(a.NoteTitle, b.NoteTitle),
			cmp.Compare(a.LineNumber, b.LineNumber))
	})
	return entries
}

func startOfWeek(date time.Time) time.Time {
	return date.AddDate(0, 0, -(int(date.Weekday())+6)%7)
}

// BuildCalendarViewDays builds a Monday-first grid. The month supplies the
// location for civil days and today. An absent or invalid active day falls
// back to the supplied month date for week and day views.
func BuildCalendarViewDays(month time.Time, activeDateKey string, view CalendarView, entries []CalendarEntry, today time.Time) []CalendarDay {
	loc := month.Location()
	active, err := DateFromKey(activeDateKey, loc)
	if err != nil {
		active = time.Date(month.Year(), month.Month(), month.Day(), 0, 0, 0, 0, loc)
	}
	reference := month
	start := startOfWeek(time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, loc))
	length := 42
	switch view {
	case CalendarViewWeek:
		reference, start, length = active, startOfWeek(active), 7
	case CalendarViewDay:
		reference, start, length = active, active, 1
	}

	byDate := make(map[string][]CalendarEntry)
	for _, entry := range entries {
		byDate[entry.DateKey] = append(byDate[entry.DateKey], entry)
	}
	todayKey := DateKey(today.In(loc))
	days := make([]CalendarDay, length)
	for i := range days {
		date := start.AddDate(0, 0, i)
		key := DateKey(date)
		days[i] = CalendarDay{
			Date: date, DateKey: key, DayLabel: strconv.Itoa(date.Day()),
			InMonth: date.Year() == reference.Year() && date.Month() == reference.Month(),
			IsToday: key == todayKey, IsActive: key == activeDateKey, Entries: byDate[key],
		}
	}
	return days
}
