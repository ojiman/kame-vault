package m3categories

import (
	"database/sql"
	"fmt"
	"testing"
)

// The category of ME decides for ME rows, by the mapping in kv.json.
func TestMapping(t *testing.T) {
	w := newWorld(t, standard())
	w.load(october(
		me{day: "10-01", text: "MARKET", category: "食費/食料品"},
		me{day: "10-02", text: "CAFE", category: "食費/カフェ"},
		me{day: "10-03", text: "SOME FOOD", category: "食費/食費"},
		me{day: "10-04", text: "THINGS", category: "その他/雑費"},
		me{day: "10-05", text: "CAR THINGS", category: "自動車/その他自動車"},
		me{day: "10-06", text: "UNKNOWN", category: "未分類/未分類"},
		me{day: "10-07", text: "HOBBY", category: "趣味/本"},
		me{day: "10-08", text: "TO THE BANK", category: "食費/食費", transfer: true},
	))
	w.want("10-01 MARKET: 食費/食料品 (source)", "10-02 CAFE: 食費/外食 (source)", "10-03 SOME FOOD: 食費 (source)",
		"10-04 THINGS: その他 (source)", "10-05 CAR THINGS: 車/その他 (source)", "10-06 UNKNOWN: -", "10-07 HOBBY: -",
		"10-08 TO THE BANK: 食費 (source)")
}

// The mapping is applied again to all stored rows when it changes. What the user set
// stays, also "uncategorized".
func TestChangedMapping(t *testing.T) {
	w := newWorld(t, settings{})
	w.load(october(
		me{day: "10-01", text: "CAFE", category: "食費/カフェ"},
		me{day: "10-02", text: "PARTY", category: "食費/カフェ"},
		me{day: "10-03", text: "ODD", category: "食費/カフェ"},
		me{day: "10-04", text: "BOOKS", category: "趣味/本"},
	), cardFile("card_1", "11-26 CAFE"))
	w.set("10-02 PARTY", "交際", 0)
	w.set("10-03 ODD", "", 0)
	fixed := []string{"10-02 PARTY: 交際 (user)", "10-03 ODD: - (user)"}
	w.want(append(fixed, "10-01 CAFE: -", "10-04 BOOKS: -", "11-26 CAFE: -")...)

	w.mustReopen(standard())
	w.want(append(fixed, "10-01 CAFE: 食費/外食 (source)", "10-04 BOOKS: -", "11-26 CAFE: 食費/外食 (history)")...)

	other := standard()
	other.mapping["食費/カフェ"], other.mapping["趣味/本"] = "趣味・娯楽", "学び"
	w.mustReopen(other)
	w.want(append(fixed, "10-01 CAFE: 趣味・娯楽 (source)", "10-04 BOOKS: 学び (source)", "11-26 CAFE: 趣味・娯楽 (history)")...)

	delete(other.mapping, "食費/カフェ")
	w.mustReopen(other)
	w.want(append(fixed, "10-01 CAFE: -", "10-04 BOOKS: 学び (source)", "11-26 CAFE: -")...)
}

// One correction is enough for a shop: later rows get it, and so do stored rows that
// have no category.
func TestLearned(t *testing.T) {
	w := newWorld(t, standard())
	w.load(cardFile("card_1", "11-26 CAFE A", "11-27 CAFE A", "11-28 ＣＡＦＥ　Ａ", "11-29 CAFE A transfer",
		"11-26 CAFE AB", "11-26 CAFE A @B"))
	w.set("11-27 CAFE A", "食費/外食", 2)
	first := []string{"11-26 CAFE A: 食費/外食 (rule)", "11-27 CAFE A: 食費/外食 (user)", "11-28 ＣＡＦＥ　Ａ: 食費/外食 (rule)",
		"11-29 CAFE A: -", "11-26 CAFE AB: -", "11-26 CAFE A @B: -"}
	w.want(first...)

	w.load(cardFile("card_2", "12-01 CAFE A", "12-02 ｃａｆｅ A", "12-03 ＣＡＦＥ A", "12-04 CAFE A transfer", "12-05 CAFE A @B"))
	w.want(append(first, "12-01 CAFE A: 食費/外食 (rule)", "12-02 ｃａｆｅ A: -", "12-03 ＣＡＦＥ A: 食費/外食 (rule)",
		"12-04 CAFE A: -", "12-05 CAFE A @B: -")...)

	w.set("11-26 CAFE A @B", "交際", 1) // the other card has its own choice
	w.load(cardFile("card_3", "12-06 CAFE A", "12-06 CAFE A @B"))
	w.wantRow("12-06 CAFE A", "食費/外食 (rule)")
	w.wantRow("12-06 CAFE A @B", "交際 (rule)")
}

// The user changes their mind. Rows that have a category keep it.
func TestSecondCorrection(t *testing.T) {
	w := newWorld(t, standard())
	w.load(cardFile("card_1", "11-26 CAFE", "11-27 CAFE"))
	w.set("11-26 CAFE", "食費/外食", 1)
	w.set("11-26 CAFE", "交際", 0)
	w.load(cardFile("card_2", "11-28 CAFE"))
	w.want("11-26 CAFE: 交際 (user)", "11-27 CAFE: 食費/外食 (rule)", "11-28 CAFE: 交際 (rule)")

	// Back to uncategorized: kv forgets the shop, and leaves this row alone from now on.
	w.set("11-28 CAFE", "", 0)
	w.load(cardFile("card_3", "11-29 CAFE"))
	w.want("11-26 CAFE: 交際 (user)", "11-27 CAFE: 食費/外食 (rule)", "11-28 CAFE: - (user)", "11-29 CAFE: -")
	w.set("11-26 CAFE", "学び", 1)
	w.want("11-26 CAFE: 学び (user)", "11-27 CAFE: 食費/外食 (rule)", "11-28 CAFE: - (user)", "11-29 CAFE: 学び (rule)")
}

// A correction changes no other row that has a category, wherever that comes from.
func TestCorrectionChangesNoCategory(t *testing.T) {
	w := newWorld(t, standard())
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}), cardFile("card_1", "11-26 CAFE", "11-27 CAFE"))
	w.set("11-26 CAFE", "交際", 0)
	w.load(cardFile("card_2", "11-28 CAFE", "11-29 CAFE"))
	w.set("11-29 CAFE", "学び", 0)
	w.want("10-05 CAFE: 食費/外食 (source)", "11-26 CAFE: 交際 (user)", "11-27 CAFE: 食費/外食 (history)",
		"11-28 CAFE: 交際 (rule)", "11-29 CAFE: 学び (user)")
}

// A row without a shop name says nothing about other rows without one.
func TestNoDescription(t *testing.T) {
	w := newWorld(t, standard())
	w.load(october(me{day: "10-05", text: "", category: "食費/カフェ"}), cardFile("card_1", "11-26 ", "11-27 "))
	w.set("11-26 ", "交際", 0)
	w.load(cardFile("card_2", "11-28 "))
	w.want("10-05 : 食費/外食 (source)", "11-26 : 交際 (user)", "11-27 : -", "11-28 : -")
}

// What ME said for a shop, for rows that are not from ME. Only the last three ME rows
// count, and only if they agree.
func TestHistory(t *testing.T) {
	cafe := func(day string) me { return me{day: day, text: "SHOP", category: "食費/カフェ"} }
	party := func(day string) me { return me{day: day, text: "SHOP", category: "交際費/交際費"} }
	unmapped := func(day string) me { return me{day: day, text: "SHOP", category: "趣味/本"} }
	with := func(r me, change func(*me)) me { change(&r); return r }
	transfer := func(r *me) { r.transfer = true }
	for name, c := range map[string]struct {
		rows []me
		want string // empty: no category
	}{
		"nothing":                         {nil, ""},
		"one row":                         {[]me{cafe("10-05")}, "食費/外食"},
		"two rows":                        {[]me{cafe("10-05"), cafe("10-06")}, "食費/外食"},
		"three rows":                      {[]me{cafe("10-05"), cafe("10-06"), cafe("10-07")}, "食費/外食"},
		"two rows differ":                 {[]me{cafe("10-05"), party("10-06")}, ""},
		"the oldest of three differs":     {[]me{party("10-05"), cafe("10-06"), cafe("10-07")}, ""},
		"the newest of three differs":     {[]me{cafe("10-05"), cafe("10-06"), party("10-07")}, ""},
		"an older one differs":            {[]me{party("10-04"), cafe("10-05"), cafe("10-06"), cafe("10-07")}, "食費/外食"},
		"the shop is new in its category": {[]me{cafe("10-04"), party("10-05"), party("10-06"), party("10-07")}, "交際"},
		"not in the order of the file":    {[]me{cafe("10-07"), cafe("10-05"), party("10-04"), cafe("10-06")}, "食費/外食"},
		"one has no mapping":              {[]me{unmapped("10-05"), cafe("10-06"), cafe("10-07")}, ""},
		"an older one has no mapping":     {[]me{unmapped("10-04"), cafe("10-05"), cafe("10-06"), cafe("10-07")}, "食費/外食"},
		"all have no mapping":             {[]me{unmapped("10-05")}, ""},
		"two ME categories, one place": {[]me{cafe("10-05"),
			with(cafe("10-06"), func(r *me) { r.category = "食費/外食" })}, "食費/外食"},
		"only transfers":         {[]me{with(cafe("10-05"), transfer)}, ""},
		"transfers do not count": {[]me{cafe("10-05"), with(party("10-06"), transfer)}, "食費/外食"},
		"another account":        {[]me{with(cafe("10-05"), func(r *me) { r.account = "Example Bank" })}, ""},
		"another shop":           {[]me{with(cafe("10-05"), func(r *me) { r.text = "SHOP 2" })}, ""},
		"written in full-width":  {[]me{with(cafe("10-05"), func(r *me) { r.text = "ＳＨＯＰ" })}, "食費/外食"},
		"the same day, by the ME ID": {[]me{with(party("10-05"), func(r *me) { r.id = "a" }), with(cafe("10-05"), func(r *me) { r.id = "d" }),
			with(cafe("10-05"), func(r *me) { r.id = "c" }), with(cafe("10-05"), func(r *me) { r.id = "b" })}, "食費/外食"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := "-"
			if c.want != "" {
				want = c.want + " (history)"
			}
			for _, cardFirst := range []bool{false, true} {
				w := newWorld(t, standard())
				files := []file{october(c.rows...), cardFile("card_1", "11-26 SHOP")}
				if cardFirst {
					files[0], files[1] = files[1], files[0]
				}
				w.load(files...)
				w.wantRow("11-26 SHOP", want)
			}
		})
	}
}

// History is only what the ME file said. A change by the user to an ME row counts as a
// choice for the shop, and not as history.
func TestHistoryIsWhatMESaid(t *testing.T) {
	w := newWorld(t, standard())
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}), cardFile("card_1", "11-26 CAFE"))
	w.set("10-05 CAFE", "交際", 0)
	w.wantRow("11-26 CAFE", "食費/外食 (history)")
	w.load(cardFile("card_2", "11-27 CAFE"))
	w.wantRow("11-27 CAFE", "交際 (rule)")
	w.set("10-05 CAFE", "", 0) // kv forgets the choice
	w.load(cardFile("card_3", "11-28 CAFE"), meFile("2026-09", me{day: "09-01", text: "CAFE", category: "食費/カフェ"}))
	w.want("09-01 CAFE: 食費/外食 (source)", "10-05 CAFE: - (user)", "11-26 CAFE: 食費/外食 (history)",
		"11-27 CAFE: 交際 (rule)", "11-28 CAFE: 食費/外食 (history)")

	// The transfer mark counts as ME gave it, also if it is another one now. No command
	// can change it yet.
	w = newWorld(t, standard())
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}, me{day: "10-06", text: "PARTY", category: "交際費/交際費", transfer: true}))
	w.database(func(db *sql.DB) error {
		_, err := db.Exec("UPDATE transactions SET is_transfer = 1 - is_transfer")
		return err
	})
	w.load(cardFile("card_1", "11-26 CAFE", "11-26 PARTY"))
	w.wantRow("11-26 CAFE", "食費/外食 (history)")
	w.wantRow("11-26 PARTY", "-")

	// History is only for rows that are not from ME.
	w = newWorld(t, standard())
	w.load(october(me{day: "10-01", text: "CAFE", category: "趣味/本"}, me{day: "10-02", text: "CAFE", category: "食費/カフェ"},
		me{day: "10-03", text: "CAFE", category: "食費/カフェ"}, me{day: "10-04", text: "CAFE", category: "食費/カフェ"}))
	w.wantRow("10-01 CAFE", "-")
}

// Each pair of sources in the order of the design: user, source, rule, history.
func TestOrderOfSources(t *testing.T) {
	w := newWorld(t, standard())
	w.load(cardFile("card_1", "11-26 CAFE", "11-26 MARKET"))
	w.set("11-26 CAFE", "交際", 0)
	w.load(october(
		me{day: "10-05", text: "CAFE", category: "食費/カフェ"}, // source before rule
		me{day: "10-06", text: "CAFE", category: "趣味/本"},   // rule if there is no source
		me{day: "10-07", text: "MARKET", category: "食費/食料品"},
	))
	w.load(cardFile("card_2", "11-27 CAFE", "11-27 MARKET", "11-28 MARKET"))
	w.set("11-27 MARKET", "学び", 0)
	w.load(cardFile("card_3", "11-29 MARKET")) // rule before history
	want := []string{"10-05 CAFE: 食費/外食 (source)", "10-06 CAFE: 交際 (rule)", "10-07 MARKET: 食費/食料品 (source)",
		"11-26 CAFE: 交際 (user)", "11-26 MARKET: 食費/食料品 (history)", "11-27 CAFE: 交際 (rule)",
		"11-27 MARKET: 学び (user)", "11-28 MARKET: 食費/食料品 (history)", "11-29 MARKET: 学び (rule)"}
	w.want(want...)

	// kv works out source and history again. The user's choices stay before both.
	w.set("10-07 MARKET", "交際", 0)
	want[2] = "10-07 MARKET: 交際 (user)"
	w.load(meFile("2026-09", me{day: "09-01", text: "OTHER", category: "食費/食料品"}))
	w.want(append(want, "09-01 OTHER: 食費/食料品 (source)")...)

	// Without the mapping of MARKET its rows have no source and no history any more. Then
	// they get what the user chose for the shop.
	less := standard()
	delete(less.mapping, "食費/食料品")
	w.mustReopen(less)
	want[4], want[7] = "11-26 MARKET: 交際 (rule)", "11-28 MARKET: 交際 (rule)"
	w.want(append(want, "09-01 OTHER: -")...)
}

// Transfers are in no total, so they get nothing from other rows. What the ME file says
// stays, and the user can still set one by hand.
func TestTransfers(t *testing.T) {
	w := newWorld(t, standard())
	w.load(october(
		me{day: "10-05", text: "CARD PAYMENT", category: "食費/カフェ"},
		me{day: "10-06", text: "CARD PAYMENT", category: "交際費/交際費", transfer: true},
		me{day: "10-07", text: "CARD PAYMENT", category: "趣味/本", transfer: true},
	), cardFile("card_1", "11-26 CARD PAYMENT transfer", "11-27 CARD PAYMENT"))
	stored := []string{"10-05 CARD PAYMENT: 食費/外食 (source)", "10-06 CARD PAYMENT: 交際 (source)", "10-07 CARD PAYMENT: -"}
	w.want(append(stored, "11-26 CARD PAYMENT: -", "11-27 CARD PAYMENT: 食費/外食 (history)")...)

	w.set("11-27 CARD PAYMENT", "学び", 0)
	w.load(cardFile("card_2", "11-28 CARD PAYMENT transfer"))
	w.want(append(stored, "11-26 CARD PAYMENT: -", "11-27 CARD PAYMENT: 学び (user)", "11-28 CARD PAYMENT: -")...)
	w.set("11-28 CARD PAYMENT", "その他", 0) // set also checks that it is still a transfer
}

// The same files give the same categories in any order, one by one or together.
func TestAnyOrder(t *testing.T) {
	files := []file{
		meFile("2026-09",
			me{day: "09-01", text: "CAFE", category: "交際費/交際費"}, // too old to count
			me{day: "09-02", text: "MARKET", category: "食費/食料品"}),
		october(
			me{day: "10-05", text: "CAFE", category: "食費/カフェ"}, me{day: "10-06", text: "CAFE", category: "食費/カフェ"},
			me{day: "10-07", text: "CAFE", category: "食費/カフェ"},
			me{day: "10-08", text: "MARKET", category: "交際費/交際費"}), // does not agree with September
		cardFile("card_1", "11-26 CAFE", "11-26 MARKET", "11-26 NEW"),
		cardFile("card_2", "11-27 CAFE", "11-27 MARKET"),
	}
	want := []string{"09-01 CAFE: 交際 (source)", "09-02 MARKET: 食費/食料品 (source)", "10-05 CAFE: 食費/外食 (source)",
		"10-06 CAFE: 食費/外食 (source)", "10-07 CAFE: 食費/外食 (source)", "10-08 MARKET: 交際 (source)",
		"11-26 CAFE: 食費/外食 (history)", "11-26 MARKET: -", "11-26 NEW: -", "11-27 CAFE: 食費/外食 (history)", "11-27 MARKET: -"}
	for _, order := range orders(len(files)) {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, standard())
			for _, i := range order {
				w.load(files[i])
			}
			w.want(want...)
		})
	}
	for _, name := range []string{"a_card", "z_card"} { // read before or after the ME files
		w := newWorld(t, standard())
		w.putInInbox(files[0], files[1], file{name + ".csv", files[2].text}, files[3])
		w.inbox()
		w.want(want...)
	}
}

// Two limits: here the order does matter, and this says how.
func TestWhereTheOrderMatters(t *testing.T) {
	// The user changed the category in ME between two exports. The first file stays.
	first := october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"})
	second := october(me{day: "10-05", text: "CAFE", category: "交際費/交際費"})
	statement := cardFile("card_1", "11-26 CAFE")
	for _, c := range []struct {
		files []file
		want  string
	}{
		{[]file{first, second, statement}, "食費/外食"}, {[]file{statement, first, second}, "食費/外食"},
		{[]file{second, first, statement}, "交際"}, {[]file{statement, second, first}, "交際"},
	} {
		w := newWorld(t, standard())
		w.load(c.files...)
		w.want("10-05 CAFE: "+c.want+" (source)", "11-26 CAFE: "+c.want+" (history)")
	}

	// A correction fills what has no category at that moment.
	statement = cardFile("card_1", "11-26 CAFE", "11-27 CAFE")
	w := newWorld(t, standard())
	w.load(first, statement)
	w.set("11-26 CAFE", "交際", 0)
	w.want("10-05 CAFE: 食費/外食 (source)", "11-26 CAFE: 交際 (user)", "11-27 CAFE: 食費/外食 (history)")
	w = newWorld(t, standard())
	w.load(statement)
	w.set("11-26 CAFE", "交際", 1)
	w.load(first)
	w.want("10-05 CAFE: 食費/外食 (source)", "11-26 CAFE: 交際 (user)", "11-27 CAFE: 交際 (rule)")
}
