package pluginkit

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// DecodeCP932 decodes Shift_JIS (CP932) text. It fails on bytes that are not
// valid CP932, and the error names the line of the first bad byte.
func DecodeCP932(b []byte) (string, error) {
	var out strings.Builder
	// A newline byte is never part of a two-byte character, so lines can be
	// decoded one at a time. The decoder replaces bad bytes with U+FFFD, which
	// CP932 itself cannot express, so finding one means the input was bad.
	for i, line := range bytes.SplitAfter(b, []byte("\n")) {
		s, err := japanese.ShiftJIS.NewDecoder().Bytes(line)
		if err != nil || bytes.ContainsRune(s, utf8.RuneError) {
			return "", fmt.Errorf("line %d: not valid CP932 text", i+1)
		}
		out.Write(s)
	}
	return out.String(), nil
}

var (
	yenPattern = regexp.MustCompile(`^-?([0-9]+|[0-9]{1,3}(,[0-9]{3})+)$`)
	yenASCII   = strings.NewReplacer(
		"０", "0", "１", "1", "２", "2", "３", "3", "４", "4",
		"５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
		"，", ",", "−", "-", "－", "-", "▲", "-",
	)
)

// ParseYen parses a yen amount: "1,234", "-500", "−500", "▲500", "１２３".
func ParseYen(s string) (int64, error) {
	a := yenASCII.Replace(s)
	if !yenPattern.MatchString(a) {
		return 0, fmt.Errorf("not a yen amount")
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(a, ",", ""), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("yen amount out of range")
	}
	return n, nil
}

// ParseDate parses s with a time package layout such as "2006/01/02". It
// returns the date as written, whatever the computer's time zone is.
func ParseDate(s, layout string) (Date, error) {
	// Not time.Parse: that one looks up time.Local when s has a zone.
	t, err := time.ParseInLocation(layout, s, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("not a date in the form %s", layout)
	}
	return dateOf(t), nil
}
