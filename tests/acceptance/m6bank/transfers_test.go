package m6bank

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/internal/web"
)

// January has a payment of the card, two payments with the same description, of which one is
// the rent, and one purchase in cash.
var (
	january = statement(900000, move{"1/8", "SHOP", -300}, move{"1/10", "CARD", -20000}, move{"1/12", "SEND", -50000},
		move{"1/25", "SEND", -80000}, move{"1/27", "CARD", -7000}, move{"1/28", "ATM", -400})
	february = statement(742300, move{"2/10", "CARD", -15000}, move{"2/12", "SEND", -50001}, move{"2/13", "SHOP", -310})
)

// The user shows kv one row. All others with the same account and description get the mark
// too, and those that come later.
func TestMarkTransfers(t *testing.T) {
	w := newWorld(t)
	w.load(january, other(otherRow{Day: "1/10", Text: "CARD", Yen: -444, Account: "second"}))
	w.wantSpending(300 + 20000 + 50000 + 80000 + 7000 + 400 + 444)
	before := w.dump()
	w.waiting = func() { w.sameAs(before) }
	w.mustKv("transfer", w.id("1/10 CARD -20000"))
	out := w.asked
	for _, row := range []string{"1/10 CARD -20000", "1/27 CARD -7000"} {
		if n := w.linesAbout(out, row); n != 1 {
			t.Errorf("%s is shown %d times before the question, want once:\n%s", row, n, out)
		}
	}
	for _, row := range []string{"1/8 SHOP -300", "1/12 SEND -50000", "1/10 CARD -444"} {
		if w.linesAbout(out, row) != 0 {
			t.Errorf("%s is shown, but does not change:\n%s", row, out)
		}
	}
	w.wantTransfers("1/10 CARD -20000", "1/27 CARD -7000")
	w.wantSpending(300 + 50000 + 80000 + 400 + 444)

	// Later rows. The person sees them after the import.
	w.putInInbox(february, other(otherRow{Day: "2/10", Text: "CARD", Yen: -555, Account: "second"}))
	out = w.mustKv("import", "--inbox")
	if w.linesAbout(out, "2/10 CARD -15000") != 1 || w.linesAbout(out, "2/10 CARD -555") != 0 || w.linesAbout(out, "1/10 CARD -20000") != 0 {
		t.Errorf("want only the new row that got the mark:\n%s", out)
	}
	w.wantTransfers("1/10 CARD -20000", "1/27 CARD -7000", "2/10 CARD -15000")

	// What kv remembers, with one row of each.
	if out := w.mustKv("transfer"); w.linesAbout(out, "2/10 CARD -15000") != 1 || strings.Contains(out, "SEND") {
		t.Errorf("kv transfer alone: want the newest row of CARD:\n%s", out)
	}

	// Taken back, for all of them and for later rows.
	w.mustKv("transfer", w.id("1/27 CARD -7000"), "--off")
	if out = w.asked; w.linesAbout(out, "1/10 CARD -20000") != 1 || w.linesAbout(out, "1/27 CARD -7000") != 1 || w.linesAbout(out, "2/10 CARD -15000") != 1 {
		t.Errorf("want the three rows that lose the mark:\n%s", out)
	}
	w.wantTransfers()
	w.load(statement(676989, move{"3/9", "SHOP", -320}, move{"3/10", "CARD", -16000}))
	w.wantTransfers()
	if out := w.mustKv("transfer"); strings.Contains(out, "CARD") {
		t.Errorf("kv still remembers it:\n%s", out)
	}
}

// Spending can have the same description as a transfer. The person sees all rows before
// something changes, and can mark one alone.
func TestSpendingWithTheSameText(t *testing.T) {
	sends := []string{"1/12 SEND -50000", "1/25 SEND -80000"}
	for name, answer := range map[string]io.Reader{"no": strings.NewReader("n\n"), "an empty line": strings.NewReader("\n"),
		"no answer": strings.NewReader(""), "nobody": nil} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.load(january)
			before := w.dump()
			code, out := w.run(true, answer, "transfer", w.id(sends[0]))
			if answer != nil {
				out = w.asked
			}
			if code != 0 || w.linesAbout(out, sends[0]) != 1 || w.linesAbout(out, sends[1]) != 1 {
				t.Errorf("exit code %d; want both rows:\n%s", code, out)
			}
			w.sameAs(before)
			w.load(february)
			w.wantTransfers()
		})
	}
	t.Run("one row alone", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.mustKv("transfer", w.id(sends[0]), "--only")
		if out := w.asked; w.linesAbout(out, sends[0]) != 1 || w.linesAbout(out, sends[1]) != 0 {
			t.Errorf("want only the row itself:\n%s", out)
		}
		w.wantTransfers(sends[0])
		w.wantSpending(300 + 20000 + 80000 + 7000 + 400)
		w.load(february) // kv remembers nothing
		w.wantTransfers(sends[0])

		// The others change, this one stays.
		w.mustKv("transfer", w.id(sends[1]))
		w.wantTransfers(sends[0], sends[1], "2/12 SEND -50001")
		w.mustKv("transfer", w.id(sends[1]), "--off")
		w.wantTransfers(sends[0])
		// The person names it itself.
		w.mustKv("transfer", w.id(sends[0]), "--off")
		if out := w.asked; w.linesAbout(out, sends[0]) != 1 {
			t.Errorf("want the row that loses the mark:\n%s", out)
		}
		w.wantTransfers()
	})
	t.Run("first alone, then with all others", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.mustKv("transfer", w.id(sends[0]), "--only")
		w.mustKv("transfer", w.id(sends[0]))
		w.wantTransfers(sends...)
		w.mustKv("transfer", w.id(sends[1]), "--off") // it is one of the others now
		w.wantTransfers()
	})
	t.Run("first with all others, then alone", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.mustKv("transfer", w.id(sends[0]))
		w.mustKv("transfer", w.id(sends[0]), "--only")
		w.mustKv("transfer", w.id(sends[1]), "--off")
		w.wantTransfers(sends[0])
	})
	t.Run("all but one", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.mustKv("transfer", w.id(sends[0]))
		w.mustKv("transfer", "--off", "--only", w.id(sends[1]))
		w.wantTransfers(sends[0])
		w.load(february)
		w.wantTransfers(sends[0], "2/12 SEND -50001")
		// The mark is set again for all of them, by another row: the rent stays.
		w.mustKv("transfer", w.id(sends[0]), "--off")
		w.wantTransfers()
		w.mustKv("transfer", w.id(sends[0]))
		w.wantTransfers(sends[0], "2/12 SEND -50001")
		// By the rent itself.
		w.mustKv("transfer", w.id(sends[1]))
		w.wantTransfers(sends[0], sends[1], "2/12 SEND -50001")
	})
	t.Run("a row comes in before the answer", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.waiting = func() { w.load(february) }
		code, out := w.kv("y\n", "transfer", w.id(sends[0]))
		if w.linesAbout(w.asked, sends[0]) != 1 || w.linesAbout(w.asked, sends[1]) != 1 {
			t.Errorf("want both rows before the answer:\n%s", w.asked)
		}
		if code == 0 || !strings.Contains(strings.TrimPrefix(out, w.asked), "change") {
			t.Errorf("exit code %d; kv does not say why it changed nothing:\n%s", code, out)
		}
		w.wantTransfers()
		w.load(statement(676989, move{"3/9", "SHOP", -320}, move{"3/12", "SEND", -50002}))
		w.wantTransfers()
	})
}

// Spaces and wide letters do not matter in a description, and everything else does (§6.4).
func TestTheSameTextInWideLetters(t *testing.T) {
	w := newWorld(t)
	w.load(statement(9000, move{"1/8", "SHOP", -1}, move{"1/10", "CARD 1", -500}, move{"1/11", "ＣＡＲＤ１", -600}, move{"1/12", "CARD 2", -700}))
	w.mustKv("transfer", w.id("1/10 CARD 1 -500"))
	w.wantTransfers("1/10 CARD 1 -500", "1/11 ＣＡＲＤ１ -600")
	w.load(statement(7199, move{"1/20", "SHOP", -1}, move{"1/21", "Ｃard　1", -510}, move{"1/22", "CARD　1", -520}))
	w.wantTransfers("1/10 CARD 1 -500", "1/11 ＣＡＲＤ１ -600", "1/22 CARD　1 -520")
}

// Rows from another file than one of a bank cannot get the mark, also not from what kv
// remembers, whatever kv.json says about the account. What a bank file itself says stays.
func TestOnlyBankRows(t *testing.T) {
	refused := func(w *world, rows ...string) {
		t.Helper()
		for _, row := range rows {
			before := w.dump()
			for _, args := range [][]string{{}, {"--only"}, {"--off"}} {
				if code, out := w.kv("y\n", append([]string{"transfer", w.id(row)}, args...)...); code == 0 {
					t.Errorf("%s %q was not refused:\n%s", row, args, out)
				}
			}
			w.sameAs(before)
		}
	}
	t.Run("a card", func(t *testing.T) {
		s := settings() // the card and the bank are one account of the kind bank
		s["account_refs"] = append(slices.Clone(s["account_refs"].([]object)[:3]), object{"plugin": "smbc_card", "ref": "vpass", "account": "bank"})
		w := makeWorld(t, s)
		w.load(january, cardFile("202702", move{"1/9", "SHOP", -444}))
		refused(w, "1/9 SHOP -444")
		if out := w.mustKv("transfer", w.id("1/8 SHOP -300")); w.linesAbout(out, "1/8 SHOP -300") != 1 || w.linesAbout(out, "1/9 SHOP -444") != 0 {
			t.Errorf("the purchase of the card is shown:\n%s", out)
		}
		w.load(cardFile("202703", move{"2/9", "SHOP", -555}))
		w.wantTransfers("1/8 SHOP -300")
	})
	t.Run("ME", func(t *testing.T) {
		w := afterMove(t, move{"11/20", "CARD", -400})
		w.load(meFile("2026-11", move{"11/20", "CARD", -400}), statement(9000, move{"11/26", "CARD", -500}, move{"11/27", "SHOP", -1}))
		refused(w, "11/20 CARD -400")
		w.mustKv("transfer", w.id("11/26 CARD -500"))
		w.wantTransfers("11/26 CARD -500")
		w.load(meFile("2026-10", move{"10/20", "CARD", -300}))
		w.wantTransfers("11/26 CARD -500")

		folder := t.TempDir()
		for _, f := range []file{meFile("2026-10", move{"10/20", "CARD", -300}), meFile("2026-11", move{"11/20", "CARD", -400})} {
			w.write(filepath.Join(folder, f.name), f.text)
		}
		w.mustKv("verify", "mf_me", folder) // fails if something is different
	})
	t.Run("the file says it", func(t *testing.T) {
		yes, no := true, false
		w := newWorld(t)
		w.load(other(otherRow{Day: "1/10", Text: "CARD", Yen: -500, Account: "bank"}, otherRow{Day: "1/11", Text: "CARD", Yen: -600, Account: "bank", Transfer: &no}, otherRow{Day: "1/12", Text: "CARD", Yen: -700, Account: "bank", Transfer: &yes}))
		w.wantTransfers("1/12 CARD -700")
		refused(w, "1/11 CARD -600", "1/12 CARD -700")
		w.mustKv("transfer", w.id("1/10 CARD -500"))
		w.wantTransfers("1/10 CARD -500", "1/12 CARD -700")
		w.load(other(otherRow{Day: "1/20", Text: "CARD", Yen: -510, Account: "bank"}, otherRow{Day: "1/21", Text: "CARD", Yen: -610, Account: "bank", Transfer: &no}))
		w.wantTransfers("1/10 CARD -500", "1/12 CARD -700", "1/20 CARD -510")
		w.mustKv("transfer", w.id("1/10 CARD -500"), "--off")
		w.wantTransfers("1/12 CARD -700")
	})
	t.Run("rows without a description", func(t *testing.T) {
		w := newWorld(t)
		w.load(other(otherRow{Day: "1/10", Text: "", Yen: -500, Account: "bank"}, otherRow{Day: "1/11", Text: "", Yen: -600, Account: "bank"}))
		w.mustKv("transfer", w.id("1/10  -500")) // they have nothing in common
		w.wantTransfers("1/10  -500")
		w.load(other(otherRow{Day: "1/12", Text: "", Yen: -700, Account: "bank"}))
		w.wantTransfers("1/10  -500")
	})
	t.Run("no such row", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		for _, args := range [][]string{{"999"}, {"SEND"}, {"1", "2"}, {"--off"}, {"--only"}} {
			if code, out := w.kv("y\n", append([]string{"transfer"}, args...)...); code == 0 {
				t.Errorf("kv transfer %q was not refused:\n%s", args, out)
			}
		}
		w.wantTransfers()
	})
}

// The purchases of a card and its payment count once, after the user has marked the payment.
// kv never marks it on its own, also if it could guess it.
func TestCardPayment(t *testing.T) {
	bank := statement(100000, move{"2/9", "INTEREST", 5}, move{"2/10", "CARD", -20000}, move{"2/11", "OTHER CARD", -30000})
	card := cardFile("202702", move{"1/5", "SHOES", -8000}, move{"1/9", "TRAIN", -12000})
	for name, c := range map[string]struct {
		files []file
		first int64 // spending after the first file
	}{"bank first": {[]file{bank, card}, 50000}, "card first": {[]file{card, bank}, 20000}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.load(c.files[0])
			w.wantTransfers()
			w.wantSpending(c.first)
			w.load(c.files[1])
			w.wantTransfers()
			w.wantSpending(20000 + 20000 + 30000)
			w.mustKv("transfer", w.id("2/10 CARD -20000"))
			w.wantTransfers("2/10 CARD -20000")
			w.wantSpending(20000 + 30000)
			w.load(c.files...)
			w.wantTransfers("2/10 CARD -20000")
			w.wantSpending(20000 + 30000)
		})
	}
}

// A transfer is in no list of spending. It has no category that kv worked out, and gets the
// one of a new row when the mark is taken away.
func TestTransfersElsewhere(t *testing.T) {
	toCheck := func(w *world) (out []string) {
		w.t.Helper()
		list, err := w.store.List(store.Filter{Show: store.ToCheck})
		if err != nil {
			w.t.Fatal(err)
		}
		for _, r := range list.Rows {
			out = append(out, text(r.Transaction))
		}
		return out
	}
	t.Run("lists", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		card, rent := "1/10 CARD -20000", "1/25 SEND -80000"
		if got := toCheck(w); !slices.Contains(got, card) || !slices.Contains(got, rent) || !strings.Contains(w.mustKv("review"), "CARD") {
			t.Errorf("before the mark: to check are %q", got)
		}
		w.mustKv("transfer", w.id(card))
		if got := toCheck(w); slices.Contains(got, card) || !slices.Contains(got, rent) || strings.Contains(w.mustKv("review"), "CARD") {
			t.Errorf("after the mark: to check are %q", got)
		}
	})
	t.Run("a learned category", func(t *testing.T) {
		w := newWorld(t)
		w.load(january)
		w.mustKv("categorize", w.id("1/12 SEND -50000"), "日用品")
		w.wantCategory("1/25 SEND -80000", "日用品 rule")
		w.mustKv("transfer", w.id("1/25 SEND -80000"))
		w.wantCategory("1/12 SEND -50000", "日用品 user") // the user set it
		w.wantCategory("1/25 SEND -80000", "")
		w.load(february)
		w.wantCategory("2/12 SEND -50001", "")
		w.mustKv("transfer", w.id("2/12 SEND -50001"), "--off", "--only")
		w.wantCategory("2/12 SEND -50001", "日用品 rule")
		w.wantCategory("1/25 SEND -80000", "")
		w.mustKv("transfer", w.id("1/25 SEND -80000"), "--off")
		w.wantCategory("1/12 SEND -50000", "日用品 user")
		w.wantCategory("1/25 SEND -80000", "日用品 rule")
	})
	t.Run("a category from ME", func(t *testing.T) {
		last := move{"11/20", "CAFE", -400}
		w := afterMove(t, last)
		w.load(meFile("2026-11", last), statement(9000, move{"11/26", "CAFE", -500}, move{"11/27", "CAFE", -600}))
		w.wantCategory("11/26 CAFE -500", "食費/外食 history")
		w.mustKv("transfer", w.id("11/26 CAFE -500"))
		w.wantCategory("11/26 CAFE -500", "")
		w.mustKv("transfer", w.id("11/26 CAFE -500"), "--off")
		w.wantCategory("11/26 CAFE -500", "食費/外食 history")

		// kv has learned another category since. A row keeps history, but a new one, and one
		// that loses the mark, get what the user said last.
		w.mustKv("categorize", w.id("11/27 CAFE -600"), "日用品")
		w.wantCategory("11/26 CAFE -500", "食費/外食 history")
		w.mustKv("transfer", w.id("11/26 CAFE -500"))
		w.mustKv("transfer", w.id("11/26 CAFE -500"), "--off")
		w.wantCategory("11/26 CAFE -500", "日用品 rule")
	})
	t.Run("kv matched add", func(t *testing.T) {
		w := newWorld(t)
		w.load(statement(900000, move{"1/8", "SHOP", -300}, move{"1/10", "ATM", -10000}), statement(889700, move{"1/10", "ATM", -10000}))
		w.mustKv("categorize", w.id("1/10 ATM -10000"), "日用品")
		w.mustKv("transfer", w.id("1/10 ATM -10000"))
		out := w.addMatched()
		w.wantTransfers("1/10 ATM -10000", "1/10 ATM -10000")
		added := w.transactions()[2]
		if added.Category != "" {
			t.Errorf("the added row has the category %q", added.Category)
		}
		if !strings.Contains(out, "2027-01-10") || !strings.Contains(out, "-10,000") {
			t.Errorf("kv does not show the added row that got the mark:\n%s", out)
		}
	})
	// The page can take back the last change of a category, but not after a mark, whatever row
	// it is on.
	for _, args := range [][]string{{"1/12 SEND -50000", "--only"}, {"1/10 CARD -20000"}, {"1/10 CARD -20000", "--only"}} {
		w := newWorld(t)
		w.load(january)
		change, err := w.store.ChangeCategory(w.row("1/12 SEND -50000").ID, "日用品")
		if err != nil {
			t.Fatal(err)
		}
		w.mustKv(append([]string{"transfer", w.id(args[0])}, args[1:]...)...)
		if err := w.store.UndoCategory(change); !errors.Is(err, store.ErrTooLate) {
			t.Errorf("undo after kv transfer %q: %v, want %v", args, err, store.ErrTooLate)
		}
		w.wantCategory("1/12 SEND -50000", "日用品 user")
	}
}

// The page shows the number that kv transfer needs in the last column, also of a row that has
// a category.
func TestNumberOnThePage(t *testing.T) {
	w := newWorld(t)
	w.load(january)
	w.mustKv("categorize", w.id("1/10 CARD -20000"), "日用品")
	site, err := web.New(w.store, web.Options{Addr: "127.0.0.1:8080", Now: time.Now, Settings: w.config.CheckCurrent})
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(w.dir, web.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"key": {strings.TrimSpace(string(key))}}
	login := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	login.Host = "127.0.0.1:8080"
	answer := httptest.NewRecorder()
	site.ServeHTTP(answer, login)
	page := httptest.NewRequest(http.MethodGet, "/transactions?period=2027-01", nil)
	page.Host = login.Host
	for _, c := range answer.Result().Cookies() {
		page.AddCookie(c)
	}
	answer = httptest.NewRecorder()
	site.ServeHTTP(answer, page)

	found := 0
	last := regexp.MustCompile(`(?s)^.*<td([^>]*)>(.*)</td>\s*</tr>$`)
	tag := regexp.MustCompile(`<[^>]*>`)
	for _, row := range regexp.MustCompile(`(?s)<tr[^>]* data-row="([0-9]+)".*?</tr>`).FindAllStringSubmatch(answer.Body.String(), -1) {
		m := last.FindStringSubmatch(row[0])
		if m == nil || !strings.Contains(m[1], `data-field="number"`) || strings.Contains(m[1]+m[2], "hidden") || strings.Contains(m[1]+m[2], "style=") {
			t.Errorf("the last column of row %s does not show its number: %q", row[1], m)
			continue
		}
		number := strings.TrimPrefix(strings.TrimSpace(tag.ReplaceAllString(m[2], "")), "#")
		// The number has to be the one that kv knows.
		if !slices.ContainsFunc(w.transactions(), func(tx store.Transaction) bool {
			return strconv.FormatInt(tx.ID, 10) == number && strings.Contains(row[0], tx.Description) && strings.Contains(row[0], tx.Date.String()) &&
				strings.Contains(row[0], strings.TrimPrefix(yen(tx.Amount.Minor), "-"))
		}) {
			t.Errorf("the number %q of row %s is not the one that kv knows", number, row[1])
		}
		found++
	}
	if found != 6 {
		t.Errorf("%d rows on the page, want 6 (status %d)", found, answer.Code)
	}
}

// Without a terminal, kv says the same about two people who have files of the same form, but
// other accounts, descriptions, days, and amounts. So its output tells none of them.
func TestNothingPrivateWithoutATerminal(t *testing.T) {
	type someone struct {
		account, name, card, send, shop, next string
		day                                   string // the days are 1/1x or 12/2x, so also the year is another one
		yen                                   int
	}
	outputs := func(p someone) (out []string) {
		s := settings()
		s["accounts"].([]object)[0]["id"], s["accounts"].([]object)[0]["name"] = p.account, p.name
		s["account_refs"].([]object)[0]["account"], s["account_refs"].([]object)[2]["account"] = p.account, p.account
		w := makeWorld(t, s)
		m := func(day int, text string, times int) move {
			return move{p.day + string(rune('0'+day)), text, -p.yen * times}
		}
		run := func(want int, args ...string) {
			t.Helper()
			code, text := w.run(false, strings.NewReader("y\n"), args...)
			if code != want {
				t.Errorf("kv %q: exit code %d, want %d:\n%s", args, code, want, text)
			}
			out = append(out, strings.Join(args, " ")+"\n"+text)
		}
		in := func(want int, f file) {
			t.Helper()
			w.putInInbox(f)
			run(want, "import", "--inbox")
			if err := os.RemoveAll(filepath.Join(w.dir, "inbox")); err != nil { // a refused file stays there
				t.Fatal(err)
			}
		}
		all := 1000 * p.yen
		in(0, statement(all, m(1, p.shop, 1), m(2, p.card, 2), m(3, p.send, 3)))
		in(0, statement(all-20*p.yen, m(5, p.next, 1), m(6, p.card, 2))) // something is missing
		w.mustKv("transfer", first(w, p.card))
		in(0, statement(all-26*p.yen, m(7, p.card, 4), m(7, p.card, 2), m(8, p.send, 1), m(8, p.card, 1))) // missing again; three get the mark
		in(0, statement(all-22*p.yen, m(7, p.next, 2), m(8, p.send, 1), m(8, p.card, 1)))                  // another balance for the last day
		in(1, statement(all, m(1, p.shop+`","`+p.card, 1)))
		in(1, file{"TeikiRireki.csv", cp932(timeDeposits + "\r\n")})
		run(1, "transfer")
		run(1, "transfer", first(w, p.send))
		run(1, "transfer", first(w, p.card), "--off")
		run(1, "matched", "list")
		return out
	}
	one := outputs(someone{"bank", "Example Bank", "CARD", "SEND", "SHOP", "NEXT", "1/1", 111})
	two := outputs(someone{"savings", "My Savings", "PLASTIC", "RENT", "CAFE", "TAX", "12/2", 23456})
	for i := range one {
		if one[i] != two[i] {
			t.Errorf("the output depends on what is in the files or in kv.json:\n%s\n%s", one[i], two[i])
		}
	}
	// It does say how many places do not fit, and how many rows got the mark: this number, and
	// no other one in the line.
	says := func(output, number, about string) bool {
		return slices.ContainsFunc(strings.Split(output, "\n"), func(line string) bool {
			return strings.Contains(line, about) && slices.Equal(regexp.MustCompile(`[0-9]+`).FindAllString(line, -1), []string{number})
		})
	}
	if !says(one[1], "1", "balance") || !says(one[2], "2", "balance") {
		t.Errorf("kv does not say that one place does not fit, and then two:\n%s\n%s", one[1], one[2])
	}
	if !says(one[2], "3", "transfer") {
		t.Errorf("kv does not say that three rows got the mark:\n%s", one[2])
	}
}

// first is the number of the first row with this description.
func first(w *world, description string) string {
	w.t.Helper()
	for _, tx := range w.transactions() {
		if tx.Description == description {
			return w.id(text(tx))
		}
	}
	w.t.Fatalf("there is no row %q", description)
	return ""
}

// A database from before this milestone. Nothing in it changes, kv still knows which files
// it imported, and bank files go in. testdata/m5.sql was made with that version, from
// made-up files.
func TestDatabaseFromM5(t *testing.T) {
	dump, err := os.ReadFile("testdata/m5.sql")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: t.TempDir()}
	w.plugins = newWorld(t).plugins
	w.database(func(db *sql.DB) error { _, err := db.Exec(string(dump)); return err })
	before := w.dump()
	for _, table := range []string{"transactions", "learned_categories", "checked_rows", "cutover"} {
		if len(before[table]) == 0 {
			t.Fatalf("this test needs a database with rows in %s", table)
		}
	}
	w.open(moveSettings())
	w.sameAs(before)
	for _, f := range oldFiles {
		if r := w.try(f); r.Status != importer.AlreadyImported {
			t.Errorf("%s: %+v", f.name, r)
		}
	}
	w.load(statement(9000, move{"11/26", "CAFE", -410}, move{"11/27", "RENT", -900}, move{"11/28", "SEND", -50}))
	w.want("10/20 CAFE -200", "11/20 CAFE -400", "11/26 BOOKS -333", "11/26 CAFE -410", "11/27 RENT -900", "11/28 SEND -50")
	w.wantChecked("after 11/27 up to 11/28")
}

// oldFiles are the files in testdata/m5.sql.
var oldFiles = []file{meFile("2026-10", move{"10/20", "CAFE", -200}), meFile("2026-11", move{"11/20", "CAFE", -400}),
	cardFile("202612", move{"11/26", "BOOKS", -333})}
