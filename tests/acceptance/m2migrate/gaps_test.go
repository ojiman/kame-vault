package m2migrate

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/importer"
)

// covering is a card file that says which days it covers. It has one row on its
// last day.
func covering(from, to string) file {
	return cardFile("card_"+from+"_"+to+".csv", from+" "+to, "CARD-A,"+to+",-100,EXAMPLE STORE "+to)
}

// silent is a card file that does not say which days it covers.
func silent(dates ...string) file {
	var lines []string
	for _, d := range dates {
		lines = append(lines, "CARD-A,"+d+",-200,EXAMPLE CAFE "+d)
	}
	return cardFile("card_"+dates[0]+".csv", "", lines...)
}

// wantGaps checks the gaps of a report, in any order.
func wantGaps(t *testing.T, r importer.FileReport, want ...string) {
	t.Helper()
	var got []string
	for _, g := range r.Gaps {
		got = append(got, fmt.Sprintf("%s %s to %s", g.Account, g.Days.From, g.Days.To))
	}
	slices.Sort(got)
	slices.Sort(want)
	if r.Status == importer.Refused || !slices.Equal(got, want) {
		t.Errorf("%s: gaps %q, want %q (reason: %s)", r.File, got, want, r.Reason)
	}
}

func afterCutover(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, with("2026-11")) // the new sources start on 25 November
	w.putInInbox(november)
	w.confirm()
	return w
}

// The first card file starts on the 28th. The 25th to the 27th are in no source,
// and kv says so with every file until they are covered.
func TestGapAfterTheCutover(t *testing.T) {
	w := afterCutover(t)
	wantGaps(t, w.load(covering("2026-11-28", "2026-11-30")), "card_a 2026-11-25 to 2026-11-27")
	wantGaps(t, w.load(covering("2026-12-01", "2026-12-10")), "card_a 2026-11-25 to 2026-11-27")
	wantGaps(t, w.load(covering("2026-11-20", "2026-11-24")), "card_a 2026-11-25 to 2026-11-27")
	wantGaps(t, w.load(covering("2026-11-20", "2026-11-25")), "card_a 2026-11-26 to 2026-11-27")
	wantGaps(t, w.load(covering("2026-11-20", "2026-11-27")))
}

// A gap can also be between two files. Two gaps are two warnings.
func TestGapBetweenFiles(t *testing.T) {
	w := afterCutover(t)
	wantGaps(t, w.load(covering("2026-11-20", "2026-11-26")))
	wantGaps(t, w.load(covering("2026-11-29", "2026-11-30")), "card_a 2026-11-27 to 2026-11-28")
	wantGaps(t, w.load(covering("2026-12-05", "2026-12-06")),
		"card_a 2026-11-27 to 2026-11-28", "card_a 2026-12-01 to 2026-12-04")
}

func TestGapsInAnyOrder(t *testing.T) {
	files := []file{
		covering("2026-11-28", "2026-11-30"),
		covering("2026-11-20", "2026-11-24"),
		covering("2026-11-20", "2026-11-25"),
		silent("2026-11-26", "2026-11-27"), // does not say that it has all of them
	}
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := afterCutover(t)
			var last importer.FileReport
			for _, i := range order {
				last = w.load(files[i])
			}
			wantGaps(t, last, "card_a 2026-11-26 to 2026-11-27")
		})
	}
}

// No file says which days it covers. Then a day without a purchase looks like a
// missing day. kv checks only the days before the first row, and says so.
func TestGapWithoutCoverage(t *testing.T) {
	w := afterCutover(t)
	for _, step := range []struct {
		file file
		gaps []string
	}{
		{silent("2026-11-28", "2026-12-05"), []string{"card_a 2026-11-25 to 2026-11-27"}},
		{silent("2026-11-22", "2026-11-24"), []string{"card_a 2026-11-25 to 2026-11-27"}},
		{silent("2026-11-23", "2026-11-25"), nil}, // reaches the first day
	} {
		r := w.load(step.file)
		wantGaps(t, r, step.gaps...)
		if strings.Join(r.Unchecked, " ") != "card_a" {
			t.Errorf("%s: unchecked accounts %q, want card_a", r.File, r.Unchecked)
		}
	}
}

// Accounts without ME history have no cutover, so nothing can be missing.
func TestNoGapWithoutMEHistory(t *testing.T) {
	w := afterCutover(t)
	r := w.load(cardFile("card_b.csv", "2026-11-28 2026-11-30", "CARD-B,2026-11-28,-700,OTHER CARD"))
	wantGaps(t, r)
	if len(r.Unchecked) != 0 {
		t.Errorf("unchecked accounts %q, want none", r.Unchecked)
	}
}
