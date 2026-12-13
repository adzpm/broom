package i18n

import (
	"math"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// numbers writes numbers the way a language does: its digits, its
// decimal separator, its grouping (1,234 in English, 1 234 in Russian,
// 12,34,567 in Hindi).
type numbers struct {
	printer *message.Printer
}

func newNumbers(lang language.Tag) numbers {
	return numbers{printer: message.NewPrinter(lang)}
}

func (n numbers) integer(v int64) string {
	return n.printer.Sprint(number.Decimal(v))
}

// decimal writes v with exactly digits decimal places.
func (n numbers) decimal(v float64, digits int) string {
	return n.printer.Sprint(number.Decimal(v, number.MinFractionDigits(digits), number.MaxFractionDigits(digits)))
}

// Decimal writes a number with the given decimal places, in the
// language in force: 1.5 in English, 1,5 in Russian.
func Decimal(v float64, digits int) string { return now().num.decimal(v, digits) }

// unit is a power of 1000 and the key of its symbol.
var units = []string{"size.kb", "size.mb", "size.gb", "size.tb", "size.pb", "size.eb"}

// Bytes writes a size the way the Finder does, in units of 1000 with
// one decimal place below ten: 512 B, 1.5 MB, 23 GB; in the language
// in force (1,5 МБ in Russian).
func Bytes(n int64) string {
	const unit = 1000

	if n < unit && n > -unit {
		return N("size.bytes", n)
	}

	value := float64(n)

	for _, key := range units {
		value /= unit

		if math.Abs(value) < unit {
			return tr(key, "value", sizeValue(value))
		}
	}

	return tr(units[len(units)-1], "value", Decimal(value, 0))
}

// sizeValue writes the number of a size: one decimal place below ten,
// none from there.
func sizeValue(v float64) string {
	const oneDecimalBelow = 10

	// Round the way the formatting does, so 9.96 is "10", not "10.0".
	if r := math.Round(v*10) / 10; math.Abs(r) < oneDecimalBelow { //nolint:mnd // tenths
		return Decimal(v, 1)
	}

	return Decimal(v, 0)
}

// Date writes a day the way the language writes it in a sentence:
// "2 Jan 2006" in English, "2 янв. 2006 г." in Russian.
func Date(t time.Time) string {
	months := []string{
		"date.jan", "date.feb", "date.mar", "date.apr", "date.may", "date.jun",
		"date.jul", "date.aug", "date.sep", "date.oct", "date.nov", "date.dec",
	}

	return T("date.day_month_year", "day", strconv.Itoa(t.Day()), "month", tr(months[t.Month()-1]),
		"year", strconv.Itoa(t.Year()))
}

// Upper puts text in capitals the way its language does: Turkish has a
// dotted capital İ, Greek drops its accents in capitals, and Chinese,
// Japanese, Korean, Thai, Hindi and Bengali have no case at all.
func Upper(lang, text string) string {
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.Und
	}

	return cases.Upper(tag).String(text)
}

// Lower puts text in small letters the way its language does.
func Lower(lang, text string) string {
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.Und
	}

	return cases.Lower(tag).String(text)
}

// Primary is the language part of a tag: "tr" of "tr-TR".
func Primary(tag string) string {
	tag = strings.ToLower(tag)
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		return tag[:i]
	}

	return tag
}
