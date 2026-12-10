package service

import (
	"fmt"
	"strings"
	"time"
)

// Date formats in templates (0.130.0, Obsidian release C): {{@today:DD MMM}}
// and {{@now:HH:mm}} write the person's date and time the way the format
// says, with the tokens Obsidian's templates use (Moment.js):
//
//	YYYY 2026   YY 26     Q 4 (quarter)
//	MMMM December   MMM Dec   MM 12   M 12
//	DD 07   D 7   Do 7th   DDDD 341 (day of year, 3 digits)   DDD 341
//	dddd Monday   ddd Mon   dd Mo   d 1 (Sunday 0)
//	WW 50   W 50 (ISO week)   GGGG 2026 (ISO week's year)
//	HH 09   H 9   hh 09   h 9 (12-hour)   mm 05   m 5   A PM   a pm
//
// Text in [square brackets] is written as it is, without the brackets; any
// other character stands for itself. @today without a format is
// YYYY-MM-DD and @now is HH:mm, as before. Viewer's templates.ts has the
// same function: keep the two in step (testdata/template-dates.json runs in
// both).

// dateTokens are the format tokens, longest first so MMMM wins over MM.
var dateTokens = []string{"YYYY", "GGGG", "MMMM", "DDDD", "dddd", "MMM", "DDD", "ddd", "YY", "MM", "DD", "Do", "dd", "WW", "HH", "hh", "mm", "Q", "M", "D", "d", "W", "H", "h", "m", "A", "a"}

// formatTemplateDate writes the moment day (YYYY-MM-DD) at clock (HH:MM) in
// format. A day that doesn't parse is written as it is.
func formatTemplateDate(day, clock, format string) string {
	t, err := time.Parse("2006-01-02 15:04", day+" "+clock)
	if err != nil {
		if t, err = time.Parse("2006-01-02", day); err != nil {
			return day
		}
	}
	var b strings.Builder
	for i := 0; i < len(format); {
		if format[i] == '[' {
			if end := strings.IndexByte(format[i+1:], ']'); end >= 0 {
				b.WriteString(format[i+1 : i+1+end])
				i += end + 2
				continue
			}
		}
		token := ""
		for _, candidate := range dateTokens {
			if strings.HasPrefix(format[i:], candidate) {
				token = candidate
				break
			}
		}
		if token == "" {
			b.WriteByte(format[i])
			i++
			continue
		}
		b.WriteString(dateToken(t, token))
		i += len(token)
	}
	return b.String()
}

func dateToken(t time.Time, token string) string {
	hour12 := t.Hour() % 12
	if hour12 == 0 {
		hour12 = 12
	}
	isoYear, isoWeek := t.ISOWeek()
	switch token {
	case "YYYY":
		return fmt.Sprintf("%04d", t.Year())
	case "YY":
		return fmt.Sprintf("%02d", t.Year()%100)
	case "GGGG":
		return fmt.Sprintf("%04d", isoYear)
	case "Q":
		return fmt.Sprint((int(t.Month())-1)/3 + 1)
	case "MMMM":
		return t.Month().String()
	case "MMM":
		return t.Month().String()[:3]
	case "MM":
		return fmt.Sprintf("%02d", int(t.Month()))
	case "M":
		return fmt.Sprint(int(t.Month()))
	case "DDDD":
		return fmt.Sprintf("%03d", t.YearDay())
	case "DDD":
		return fmt.Sprint(t.YearDay())
	case "DD":
		return fmt.Sprintf("%02d", t.Day())
	case "D":
		return fmt.Sprint(t.Day())
	case "Do":
		return ordinal(t.Day())
	case "dddd":
		return t.Weekday().String()
	case "ddd":
		return t.Weekday().String()[:3]
	case "dd":
		return t.Weekday().String()[:2]
	case "d":
		return fmt.Sprint(int(t.Weekday()))
	case "WW":
		return fmt.Sprintf("%02d", isoWeek)
	case "W":
		return fmt.Sprint(isoWeek)
	case "HH":
		return fmt.Sprintf("%02d", t.Hour())
	case "H":
		return fmt.Sprint(t.Hour())
	case "hh":
		return fmt.Sprintf("%02d", hour12)
	case "h":
		return fmt.Sprint(hour12)
	case "mm":
		return fmt.Sprintf("%02d", t.Minute())
	case "m":
		return fmt.Sprint(t.Minute())
	case "A":
		if t.Hour() < 12 {
			return "AM"
		}
		return "PM"
	case "a":
		if t.Hour() < 12 {
			return "am"
		}
		return "pm"
	}
	return token
}

func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}
