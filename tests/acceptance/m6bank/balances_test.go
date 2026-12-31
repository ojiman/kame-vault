package m6bank

import (
	"slices"
	"strings"
	"testing"
)

// The balance of a day is the one after its last row, from the file that knows most of the
// day. It does not matter which file comes first.
func TestBalanceOfADay(t *testing.T) {
	before := move{"1/8", "BEFORE", -10}
	for name, c := range map[string]struct {
		files []file
		want  []string
	}{
		"the last row of a day counts": {
			[]file{statement(1010, before, move{"1/10", "A", -100}, move{"1/10", "B", 30})},
			[]string{"1/10 930"}},
		"the oldest day has none": {
			[]file{statement(1000, move{"1/10", "A", -100}, move{"1/10", "B", 30})}, nil},
		"three downloads on one day, the first and the last with the same balance": {
			[]file{statement(1010, before, move{"1/10", "A", -100}),
				statement(1010, before, move{"1/10", "A", -100}, move{"1/10", "B", -50}),
				statement(1010, before, move{"1/10", "A", -100}, move{"1/10", "B", -50}, move{"1/10", "C", 50})},
			[]string{"1/10 900"}},
		"three downloads on one day": {
			[]file{statement(1010, before, move{"1/10", "A", -100}),
				statement(1010, before, move{"1/10", "A", -100}, move{"1/10", "B", -50}),
				statement(1010, before, move{"1/10", "A", -100}, move{"1/10", "B", -50}, move{"1/10", "C", 20})},
			[]string{"1/10 870"}},
		"a file that starts on that day has only a part of it": {
			[]file{statement(1010, before, move{"1/10", "A", -100}),
				statement(900, move{"1/10", "B", -50}, move{"1/10", "C", -50}, move{"1/11", "D", -1})},
			[]string{"1/10 900", "1/11 799"}},
	} {
		t.Run(name, func(t *testing.T) {
			inEveryOrder(t, newWorld, c.files, func(w *world) { w.wantBalances(c.want...) })
		})
	}
}

// Two files have the same number of rows for a day, and another balance: a row of the day
// before came late. The first balance stays and kv says so, but does not use it to check
// the rows. A file with more rows of the day settles it.
func TestTwoBalancesForOneDay(t *testing.T) {
	start := move{"1/8", "BEFORE", -10}
	early := statement(1010, start, move{"1/9", "A", -100}, move{"1/10", "B", -30})
	late := statement(1010, start, move{"1/9", "A", -100}, move{"1/9", "LATE", 50}, move{"1/10", "B", -30}, move{"1/11", "C", -7})
	more := statement(1010, start, move{"1/9", "A", -100}, move{"1/9", "LATE", 50}, move{"1/10", "B", -30}, move{"1/10", "D", -5}, move{"1/11", "C", -7})
	for name, c := range map[string]struct {
		files []file
		want  []string
	}{
		"early first": {[]file{early, late}, []string{"1/9 950", "1/10 870", "1/11 913"}},
		"late first":  {[]file{late, early}, []string{"1/9 950", "1/10 920", "1/11 913"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.load(c.files[0])
			w.putInInbox(c.files[1])
			// 1/10 is in line 2 of the early file, and in line 3 of the late one.
			line := map[string]string{"early first": "3", "late first": "2"}[name]
			if out := w.mustKv("import", "--inbox"); !saysNumber(out, line, "balance") {
				t.Errorf("kv does not name line %s, where the balance is another one:\n%s", line, out)
			}
			w.wantBalances(c.want...)
			w.wantChecked("after 1/9 up to 1/11")
		})
	}
	inEveryOrder(t, newWorld, []file{early, late, more}, func(w *world) {
		b, err := w.store.Balances()
		if err != nil || len(b) != 3 || b[1].Amount.Minor != 915 {
			w.t.Errorf("balances %+v, %v, want 915 on 1/10", b, err)
		}
	})
	// The same without 1/11: once it is settled, the balance of 1/10 is used.
	early = statement(1010, start, move{"1/9", "A", -100}, move{"1/10", "B", -30})
	late = statement(1010, start, move{"1/9", "A", -100}, move{"1/9", "LATE", 50}, move{"1/10", "B", -30})
	more = statement(1010, start, move{"1/9", "A", -100}, move{"1/9", "LATE", 50}, move{"1/10", "B", -30}, move{"1/10", "D", -5})
	inEveryOrder(t, newWorld, []file{early, late}, func(w *world) { w.wantChecked("nothing") })
	inEveryOrder(t, newWorld, []file{early, late, more}, func(w *world) { w.wantChecked("after 1/9 up to 1/10") })
}

// Between two balances, the stored rows have to add up to the difference.
func TestBalancesCheckTheRows(t *testing.T) {
	first := statement(0, move{"1/5", "SALARY", 3000}, move{"1/8", "SHOP", -20}, move{"1/10", "CARD", -500}) // then 2480
	second := statement(2480, move{"1/12", "ATM", -100}, move{"1/17", "RENT", -200})                         // then 2180
	third := statement(2180, move{"1/18", "SHOP", -50}, move{"1/24", "CARD", -150})                          // then 1980
	for name, c := range map[string]struct {
		files   []file
		checked string
		gaps    []string
	}{
		"everything fits": {[]file{first, second, third}, "after 1/8 up to 1/24", nil},
		"a file in between was left out": {[]file{first, third}, "after 1/8 up to 1/24",
			[]string{"after 1/10 up to 1/24: -300"}},
		"two places": {[]file{first, third, statement(1000, move{"1/30", "A", -1}, move{"1/31", "B", -1})}, "after 1/8 up to 1/31",
			[]string{"after 1/10 up to 1/24: -300", "after 1/24 up to 1/31: -980"}},
		"the bank wrote a row in another way": {
			[]file{statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "CARD", -500}, move{"1/11", "ATM", -100}),
				statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "CARD PAYMENT", -500}, move{"1/11", "ATM", -100})},
			"after 1/9 up to 1/11", []string{"after 1/9 up to 1/11: 500"}},
		"one file ends in the middle of a day, and the next one starts there": {
			[]file{statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "MORNING", -300}),
				statement(2650, move{"1/10", "EVENING", 50}, move{"1/11", "ATM", -10})},
			"after 1/9 up to 1/11", nil},
		"a row of the day before came late": {
			[]file{statement(3000, move{"1/7", "SHOP", -20}, move{"1/8", "TAX", -30}, move{"1/9", "A", -40}, move{"1/10", "B", -300}),
				statement(3000, move{"1/7", "SHOP", -20}, move{"1/8", "TAX", -30}, move{"1/9", "A", -40}, move{"1/9", "LATE", 50},
					move{"1/10", "B", -300}, move{"1/11", "C", -10})},
			"after 1/8 up to 1/11", nil},
		"only one balance": {[]file{statement(0, move{"1/5", "SALARY", 3000}, move{"1/8", "SHOP", -20})}, "nothing", nil},
		"two rows left out that add up to zero are not found": {
			[]file{first, statement(2480, move{"1/18", "SHOP", -50}, move{"1/24", "CARD", -150})}, "after 1/8 up to 1/24", nil},
	} {
		t.Run(name, func(t *testing.T) {
			inEveryOrder(t, newWorld, c.files, func(w *world) {
				w.wantChecked(c.checked, c.gaps...)
			})
		})
	}
}

// What the user does afterwards. The user leaves out a row that is there twice, and then
// the message ends. Leaving out a real row does not start it.
func TestTheUserCorrects(t *testing.T) {
	a := statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "CARD", -500}, move{"1/11", "ATM", -100})
	b := statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "CARD PAYMENT", -500}, move{"1/11", "ATM", -100})
	t.Run("a row that is there twice is left out", func(t *testing.T) {
		w := newWorld(t)
		w.load(a, b)
		w.wantChecked("after 1/9 up to 1/11", "after 1/9 up to 1/11: 500")
		w.leaveOut("1/10 CARD -500")
		w.wantChecked("after 1/9 up to 1/11")
	})
	t.Run("a real row is left out", func(t *testing.T) {
		w := newWorld(t)
		w.load(a)
		w.leaveOut("1/10 CARD -500")
		w.wantChecked("after 1/9 up to 1/11")
	})
	// Only what the user left out: if the file says that a row is in no total, it is in the
	// balance all the same.
	t.Run("the file leaves a row out", func(t *testing.T) {
		no := false
		for left, gaps := range map[int64][]string{1900: nil, 2400: {"after 1/9 up to 1/11: 500"}} {
			w := newWorld(t)
			w.load(other(otherRow{Day: "1/9", Text: "SHOP", Yen: -20, Account: "bank", Left: 3000},
				otherRow{Day: "1/10", Text: "FEE", Yen: -500, Account: "bank", InTotals: &no},
				otherRow{Day: "1/11", Text: "RENT", Yen: -600, Account: "bank", Left: left}))
			w.wantChecked("after 1/9 up to 1/11", gaps...)
			w.wantSpending(20 + 600) // and in the totals it does not count
		}
	})
	t.Run("a transfer is marked", func(t *testing.T) {
		w := newWorld(t)
		w.load(a)
		w.mustKv("transfer", w.id("1/10 CARD -500"))
		w.wantTransfers("1/10 CARD -500")
		w.wantChecked("after 1/9 up to 1/11")
	})
	// Two equal rows of one day, each alone in a file: kv stores one. The balances show that
	// the other one is missing, and then the user adds it.
	morning := statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "ATM", -100})
	evening := statement(2850, move{"1/10", "ATM", -100}, move{"1/11", "CARD", -7})
	for name, files := range map[string][]file{"morning first": {morning, evening}, "evening first": {evening, morning}} {
		t.Run("two equal rows, "+name, func(t *testing.T) {
			w := newWorld(t)
			w.load(files...)
			w.wantChecked("after 1/9 up to 1/11", "after 1/10 up to 1/11: -100")
			w.addMatched()
			w.wantChecked("after 1/9 up to 1/11")
		})
	}
	t.Run("a row is added that was there already", func(t *testing.T) {
		w := newWorld(t)
		w.load(statement(3000, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "ATM", -100}, move{"1/11", "CARD", -7}),
			statement(2950, move{"1/10", "ATM", -100}))
		w.wantChecked("after 1/9 up to 1/11")
		said := w.addMatched()
		w.wantChecked("after 1/9 up to 1/11", "after 1/9 up to 1/11: 100")
		if !saysGap(said, "2027-01-09", "2027-01-11", "100") {
			t.Errorf("kv matched add does not say that the rows do not fit any more:\n%s", said)
		}
	})
	// The balance of that day is not used then. If it is the first one, or the last one, the row
	// is not checked, and kv says which days are.
	t.Run("such a row on the first day", func(t *testing.T) {
		w := newWorld(t)
		w.load(statement(3000, move{"1/7", "A", -1}, move{"1/8", "ATM", -100}, move{"1/9", "TAX", -30}, move{"1/10", "SHOP", -20}),
			statement(2999, move{"1/8", "ATM", -100}))
		w.wantChecked("after 1/8 up to 1/10")
		said := w.addMatched()
		w.wantChecked("after 1/9 up to 1/10")
		if !strings.Contains(said, "2027-01-09") || !strings.Contains(said, "2027-01-10") || strings.Contains(said, "2027-01-08") {
			t.Errorf("kv matched add does not say which days are checked now:\n%s", said)
		}
	})
	t.Run("such a row on the last day", func(t *testing.T) {
		w := newWorld(t)
		w.load(statement(3000, move{"1/7", "A", -1}, move{"1/8", "SHOP", -20}, move{"1/9", "TAX", -30}, move{"1/10", "ATM", -100}),
			statement(2949, move{"1/10", "ATM", -100}))
		w.wantChecked("after 1/8 up to 1/10")
		w.addMatched()
		w.wantChecked("after 1/8 up to 1/9")
	})
}

// Every account is checked on its own.
func TestTwoAccounts(t *testing.T) {
	second := func(first, last int64) file {
		return other(otherRow{Day: "1/8", Text: "SHOP", Yen: -5, Account: "second", Left: first},
			otherRow{Day: "1/10", Text: "RENT", Yen: -70, Account: "second", Left: last})
	}
	bank := []file{statement(0, move{"1/5", "SALARY", 9000}, move{"1/8", "SHOP", -20}, move{"1/10", "CARD", -500}),
		statement(8480, move{"1/12", "ATM", -1000}, move{"1/17", "RENT", -2000}), statement(5480, move{"1/18", "SHOP", -50}, move{"1/24", "CARD", -150})}
	for name, c := range map[string]struct {
		files []file
		want  []string
	}{
		"both fit": {append(slices.Clone(bank), second(700, 630)), []string{"bank after 1/8 up to 1/24", "second after 1/8 up to 1/10"}},
		"one does not fit": {append(slices.Clone(bank), second(700, 600)),
			[]string{"bank after 1/8 up to 1/24", "second after 1/8 up to 1/10", "second after 1/8 up to 1/10: -30"}},
		"the other one does not fit": {[]file{bank[0], bank[2], second(700, 630)},
			[]string{"bank after 1/8 up to 1/24", "bank after 1/10 up to 1/24: -3000", "second after 1/8 up to 1/10"}},
	} {
		t.Run(name, func(t *testing.T) {
			inEveryOrder(t, newWorld, c.files, func(w *world) { w.wantAllChecked(c.want...) })
		})
	}
	// The import of a file for one account still names the other one.
	w := newWorld(t)
	w.load(second(700, 600))
	w.putInInbox(bank[0])
	if out := w.mustKv("import", "--inbox"); !slices.ContainsFunc(strings.Split(out, "\n"), func(l string) bool {
		return strings.Contains(l, "second") && strings.Contains(l, "2027-01-08") && strings.Contains(l, "2027-01-10") && strings.Contains(l, "-30")
	}) {
		t.Errorf("kv does not name the account second:\n%s", out)
	}
}

// saysNumber finds a line with this number that is about this.
func saysNumber(output, number, about string) bool {
	return slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
		words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" .,:;()", r) })
		return strings.Contains(line, about) && slices.Contains(words, number)
	})
}

// saysGap finds a line with these two days and this difference.
func saysGap(output, after, to, difference string) bool {
	return slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
		words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" :;[]()", r) })
		return slices.Contains(words, "bank") && slices.Contains(words, after) && slices.Contains(words, to) && slices.Contains(words, difference)
	})
}

// After an import a person sees the account, the days, and the difference, and which days
// are checked. It is there with every import until the rows fit.
func TestWhatThePersonSees(t *testing.T) {
	w := newWorld(t)
	first := statement(0, move{"1/5", "SALARY", 9000}, move{"1/8", "SHOP", -20}, move{"1/10", "CARD", -500})
	second := statement(8480, move{"1/12", "ATM", -1000}, move{"1/17", "RENT", -2000})
	third := statement(5480, move{"1/18", "SHOP", -50}, move{"1/24", "CARD", -150})
	importing := func(f file) string {
		t.Helper()
		w.putInInbox(f)
		return w.mustKv("import", "--inbox")
	}
	checked := func(output, after, to string) bool { // the days, without a difference
		return slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
			return strings.Contains(line, "bank") && strings.Contains(line, after) && strings.Contains(line, to) && !strings.Contains(line, "3,000")
		})
	}
	if out := importing(first); saysGap(out, "2027-01-08", "2027-01-10", "0") || !checked(out, "2027-01-08", "2027-01-10") {
		t.Errorf("first import: want only that the rows after 1/8 up to 1/10 are checked:\n%s", out)
	}
	for _, f := range []file{third, cardFile("202702", move{"1/10", "SHOP", -40})} {
		if out := importing(f); !saysGap(out, "2027-01-10", "2027-01-24", "-3,000") || !checked(out, "2027-01-08", "2027-01-24") {
			t.Errorf("a file is missing, and kv does not say so with the import of %s:\n%s", f.name, out)
		}
	}
	if out := importing(second); strings.Contains(out, "3,000") || !checked(out, "2027-01-08", "2027-01-24") {
		t.Errorf("everything is there now:\n%s", out)
	}
	w.putInInbox(statement(0, move{"1/30", "A", -1}))
	if out := w.mustKv("import", "--inbox", "--dry-run"); checked(out, "2027-01-08", "2027-01-24") {
		t.Errorf("a dry run checks nothing:\n%s", out)
	}
}

// Rows from before the cutover come from ME, those after it from the bank. The balances are
// checked from the cutover on, whatever ME has on the days before it.
func TestAfterME(t *testing.T) {
	last := []move{{"11/20", "CAFE", -400}, {"11/24", "LAST", -600}}
	bank := statement(9000, move{"11/10", "CAFE", -300}, move{"11/20", "CAFE", -400}, move{"11/24", "LAST", -600}, move{"11/24", "NOT IN ME", -70},
		move{"11/25", "CAFE", -410}, move{"11/30", "RENT", -900}, move{"12/2", "CARD", -500})
	card := cardFile("202612", move{"11/28", "BOOKS", -333})
	balances := []string{"11/20 8300", "11/24 7630", "11/25 7220", "11/30 6320", "12/2 5820"}
	files := []file{meFile("2026-10", move{"10/20", "CAFE", -200}), meFile("2026-11", last...), bank, card}
	inEveryOrder(t, func(t *testing.T) *world { return afterMove(t, last...) }, files, func(w *world) {
		w.want("10/20 CAFE -200", "11/20 CAFE -400", "11/24 LAST -600", "11/25 CAFE -410", "11/28 BOOKS -333", "11/30 RENT -900", "12/2 CARD -500")
		w.wantBalances(balances...)
		w.wantChecked("after 11/25 up to 12/2")
	})
	t.Run("before the ME files are imported", func(t *testing.T) {
		w := afterMove(t, last...)
		if r := w.try(bank); r.Inserted != 3 || r.SkippedByCutover != 4 {
			t.Errorf("%d rows stored and %d skipped, want 3 and 4: %+v", r.Inserted, r.SkippedByCutover, r)
		}
		w.want("11/25 CAFE -410", "11/30 RENT -900", "12/2 CARD -500")
		w.wantBalances(balances...)
		w.wantChecked("after 11/25 up to 12/2")
	})
	t.Run("an account without ME", func(t *testing.T) {
		w := newWorld(t)
		w.load(bank)
		if n := len(w.transactions()); n != 7 {
			t.Errorf("%d rows, want all 7", n)
		}
		w.wantChecked("after 11/20 up to 12/2")
	})
	t.Run("all in the inbox together", func(t *testing.T) {
		w := afterMove(t, last...)
		w.putInInbox(bank, card)
		w.mustKv("import", "--inbox")
		w.want("11/20 CAFE -400", "11/24 LAST -600", "11/25 CAFE -410", "11/28 BOOKS -333", "11/30 RENT -900", "12/2 CARD -500")
		w.wantBalances(balances...)
	})
}
