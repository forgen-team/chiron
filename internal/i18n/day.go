package i18n

import (
	"fmt"
	"time"
)

// DayKey is the key of a date message (D). It is not in the catalogs: its
// text is the day itself in the reader's language — "Nov 6" / "11월 6일",
// with the year when it is not this year ("Nov 6, 2025" / "2025년 11월 6일"),
// the same form as the web's storedDay. A raw "2026-11-06" never reaches a
// screen sentence (oss-r5 M4 / r6 Y1).
const DayKey = "date.day"

// today is the clock for "this year"; tests pin it.
var today = time.Now

// D is a date param: day is a calendar day "2006-01-02" (longer stored
// values keep their first ten characters). Stored with the message, it
// renders when read, so a language change reads right too.
func D(name, day string) Param { return L(name, M(DayKey, P("day", day))) }

// DayText is day ("2006-01-02…") as a short date in lang. A value that is
// not a date is returned as it is.
func DayText(lang, day string) string {
	if len(day) < 10 {
		return day
	}
	d, err := time.Parse(time.DateOnly, day[:10])
	if err != nil {
		return day
	}
	withYear := d.Year() != today().Year()
	if lang == KO {
		if withYear {
			return fmt.Sprintf("%d년 %d월 %d일", d.Year(), int(d.Month()), d.Day())
		}
		return fmt.Sprintf("%d월 %d일", int(d.Month()), d.Day())
	}
	if withYear {
		return d.Format("Jan 2, 2006")
	}
	return d.Format("Jan 2")
}
