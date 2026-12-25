package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
)

type segmentedFieldKind uint8

const (
	segmentedMonth segmentedFieldKind = iota
	segmentedDay
	segmentedYear
	segmentedHour
	segmentedMinute
	segmentedDayPeriod
	segmentedWeek
)

type segmentedField struct {
	kind segmentedFieldKind
	text string
}

type segmentedInputState struct {
	node       *dom.Node
	typ        string
	fields     []segmentedField
	active     int
	replace    bool
	serialized string
}

func segmentedInputType(n *dom.Node) string {
	if n == nil || !n.Element() || n.Data != "input" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(n.GetAttribute("type"))) {
	case "date", "month", "week", "time", "datetime-local":
		return strings.ToLower(strings.TrimSpace(n.GetAttribute("type")))
	}
	return ""
}

func segmentedFieldsForType(typ string) []segmentedField {
	switch typ {
	case "date":
		return []segmentedField{{kind: segmentedMonth}, {kind: segmentedDay}, {kind: segmentedYear}}
	case "month":
		return []segmentedField{{kind: segmentedMonth}, {kind: segmentedYear}}
	case "week":
		return []segmentedField{{kind: segmentedWeek}, {kind: segmentedYear}}
	case "time":
		return []segmentedField{{kind: segmentedHour}, {kind: segmentedMinute}, {kind: segmentedDayPeriod}}
	case "datetime-local":
		return []segmentedField{{kind: segmentedMonth}, {kind: segmentedDay}, {kind: segmentedYear}, {kind: segmentedHour}, {kind: segmentedMinute}, {kind: segmentedDayPeriod}}
	default:
		return nil
	}
}

func newSegmentedInputState(n *dom.Node, typ string) *segmentedInputState {
	fields := segmentedFieldsForType(typ)
	if n == nil || len(fields) == 0 {
		return nil
	}
	state := &segmentedInputState{node: n, typ: typ, fields: fields, replace: true, serialized: n.InputControlValue()}
	state.populateFromValue(n.InputControlValue())
	return state
}

func (st *segmentedInputState) field(kind segmentedFieldKind) *segmentedField {
	for i := range st.fields {
		if st.fields[i].kind == kind {
			return &st.fields[i]
		}
	}
	return nil
}

func (st *segmentedInputState) setField(kind segmentedFieldKind, text string) {
	if f := st.field(kind); f != nil {
		f.text = text
	}
}

func (st *segmentedInputState) populateFromValue(value string) {
	if value == "" {
		return
	}
	switch st.typ {
	case "date":
		st.populateDate(value)
	case "month":
		st.populateMonth(value)
	case "week":
		st.populateWeek(value)
	case "time":
		st.populateTime(value)
	case "datetime-local":
		datePart, timePart, ok := strings.Cut(value, "T")
		if !ok {
			return
		}
		st.populateDate(datePart)
		st.populateTime(timePart)
	}
}

func (st *segmentedInputState) populateDate(value string) {
	parts := strings.Split(value, "-")
	if len(parts) != 3 {
		return
	}
	st.setField(segmentedYear, parts[0])
	st.setField(segmentedMonth, parts[1])
	st.setField(segmentedDay, parts[2])
}

func (st *segmentedInputState) populateMonth(value string) {
	parts := strings.Split(value, "-")
	if len(parts) != 2 {
		return
	}
	st.setField(segmentedYear, parts[0])
	st.setField(segmentedMonth, parts[1])
}

func (st *segmentedInputState) populateWeek(value string) {
	yearPart, weekPart, ok := strings.Cut(value, "-W")
	if !ok {
		return
	}
	st.setField(segmentedYear, yearPart)
	st.setField(segmentedWeek, weekPart)
}

func (st *segmentedInputState) populateTime(value string) {
	parts := strings.Split(value, ":")
	if len(parts) < 2 {
		return
	}
	hour, errHour := strconv.Atoi(parts[0])
	minute, errMinute := strconv.Atoi(parts[1])
	if errHour != nil || errMinute != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return
	}
	period := "am"
	if hour >= 12 {
		period = "pm"
	}
	hour12 := hour % 12
	if hour12 == 0 {
		hour12 = 12
	}
	st.setField(segmentedHour, strconv.Itoa(hour12))
	st.setField(segmentedMinute, parts[1])
	if st.field(segmentedDayPeriod) != nil {
		st.setField(segmentedDayPeriod, period)
	}
}

func segmentedFieldLimit(kind segmentedFieldKind) int {
	switch kind {
	case segmentedMonth, segmentedDay, segmentedMinute, segmentedWeek:
		return 2
	case segmentedHour:
		return 2
	case segmentedDayPeriod:
		return 2
	case segmentedYear:
		return 6
	default:
		return 2
	}
}

func parseSegmentedDigits(text string, min, max int) (int, bool) {
	if text == "" {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < min || value > max {
		return 0, false
	}
	return value, true
}

func serializeSegmentedDate(st *segmentedInputState) (int, int, int, bool) {
	monthField := st.field(segmentedMonth)
	dayField := st.field(segmentedDay)
	yearField := st.field(segmentedYear)
	if monthField == nil || dayField == nil || yearField == nil {
		return 0, 0, 0, false
	}
	if len(yearField.text) < 4 {
		return 0, 0, 0, false
	}
	month, okMonth := parseSegmentedDigits(monthField.text, 1, 12)
	day, okDay := parseSegmentedDigits(dayField.text, 1, 31)
	year, okYear := parseSegmentedDigits(yearField.text, 1, 999999)
	if !okMonth || !okDay || !okYear {
		return 0, 0, 0, false
	}
	check := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if check.Year() != year || int(check.Month()) != month || check.Day() != day {
		return 0, 0, 0, false
	}
	return year, month, day, true
}

func serializeSegmentedTime(st *segmentedInputState) (int, int, bool) {
	hourField := st.field(segmentedHour)
	minuteField := st.field(segmentedMinute)
	if hourField == nil || minuteField == nil {
		return 0, 0, false
	}
	period := "am"
	if periodField := st.field(segmentedDayPeriod); periodField != nil && periodField.text != "" {
		switch strings.ToLower(periodField.text) {
		case "a", "am":
			period = "am"
		case "p", "pm":
			period = "pm"
		default:
			return 0, 0, false
		}
	}
	hour, okHour := parseSegmentedDigits(hourField.text, 1, 12)
	minute, okMinute := parseSegmentedDigits(minuteField.text, 0, 59)
	if !okHour || !okMinute {
		return 0, 0, false
	}
	if period == "am" {
		if hour == 12 {
			hour = 0
		}
	} else if hour != 12 {
		hour += 12
	}
	return hour, minute, true
}

func serializeSegmentedValue(typ string, st *segmentedInputState) (string, bool) {
	switch typ {
	case "date":
		year, month, day, ok := serializeSegmentedDate(st)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%04d-%02d-%02d", year, month, day), true
	case "month":
		monthField := st.field(segmentedMonth)
		yearField := st.field(segmentedYear)
		if monthField == nil || yearField == nil || len(yearField.text) < 4 {
			return "", false
		}
		month, okMonth := parseSegmentedDigits(monthField.text, 1, 12)
		year, okYear := parseSegmentedDigits(yearField.text, 1, 999999)
		if !okMonth || !okYear {
			return "", false
		}
		return fmt.Sprintf("%04d-%02d", year, month), true
	case "week":
		weekField := st.field(segmentedWeek)
		yearField := st.field(segmentedYear)
		if weekField == nil || yearField == nil || len(yearField.text) < 4 {
			return "", false
		}
		week, okWeek := parseSegmentedDigits(weekField.text, 1, 53)
		year, okYear := parseSegmentedDigits(yearField.text, 1, 999999)
		if !okWeek || !okYear {
			return "", false
		}
		return fmt.Sprintf("%04d-W%02d", year, week), true
	case "time":
		hour, minute, ok := serializeSegmentedTime(st)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%02d:%02d", hour, minute), true
	case "datetime-local":
		year, month, day, okDate := serializeSegmentedDate(st)
		hour, minute, okTime := serializeSegmentedTime(st)
		if !okDate || !okTime {
			return "", false
		}
		return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d", year, month, day, hour, minute), true
	default:
		return "", false
	}
}

func (s *Session) ensureSegmentedInputLocked() *segmentedInputState {
	typ := segmentedInputType(s.focus)
	if typ == "" {
		return nil
	}
	if s.segmentedFocus == nil || s.segmentedFocus.node != s.focus || s.segmentedFocus.typ != typ || s.segmentedFocus.serialized != s.controlValue(s.focus) {
		s.segmentedFocus = newSegmentedInputState(s.focus, typ)
	}
	return s.segmentedFocus
}

func (s *Session) advanceSegmentedFocusLocked(backwards bool) bool {
	st := s.ensureSegmentedInputLocked()
	if st == nil || len(st.fields) == 0 {
		return false
	}
	if backwards {
		if st.active > 0 {
			st.active--
			st.replace = true
			return true
		}
		return false
	}
	if st.active < len(st.fields)-1 {
		st.active++
		st.replace = true
		return true
	}
	return false
}

func (s *Session) editSegmentedControlLocked(action EditAction, r rune) (bool, []trustedEvent) {
	st := s.ensureSegmentedInputLocked()
	if st == nil || st.active < 0 || st.active >= len(st.fields) {
		return false, nil
	}
	field := &st.fields[st.active]
	modified := false
	switch action {
	case EditRune:
		if r < 0x20 {
			return false, nil
		}
		if st.replace {
			field.text = ""
			st.replace = false
		}
		if field.kind == segmentedDayPeriod {
			ch := r
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			switch {
			case ch == 'a' || ch == 'p':
				field.text = string(ch)
				modified = true
			case ch == 'm' && len(field.text) == 1 && (field.text[0] == 'a' || field.text[0] == 'p'):
				field.text += "m"
				modified = true
			}
		} else {
			if r < '0' || r > '9' {
				return false, nil
			}
			if len(field.text) >= segmentedFieldLimit(field.kind) {
				return false, nil
			}
			field.text += string(r)
			modified = true
		}
	case EditBackspace, EditDelete:
		if field.text == "" {
			return false, nil
		}
		field.text = ""
		st.replace = false
		modified = true
	default:
		return false, nil
	}
	if !modified {
		return false, nil
	}
	value, ok := serializeSegmentedValue(st.typ, st)
	if !ok {
		value = ""
	}
	var events []trustedEvent
	if value != s.controlValue(st.node) {
		s.setControlValue(st.node, value)
		st.node.UserInteracted = true
		st.node.MarkStyleDirty()
		events = append(events, trustedEvent{st.node, dom.NewTrustedEvent("input", true, true)})
	}
	st.serialized = s.controlValue(st.node)
	return true, events
}
