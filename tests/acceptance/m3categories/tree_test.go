package m3categories

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ojiman/kame-vault/internal/config"
)

func load(t *testing.T, o settings) (*config.Config, error) {
	t.Helper()
	w := &world{t: t, dir: t.TempDir()}
	w.write(w.dir+"/kv.json", o.json(t))
	return config.Load(w.dir)
}

// Without categories in kv.json, the tree is the one in the design. A tree in kv.json
// replaces all of it.
func TestTree(t *testing.T) {
	for name, c := range map[string]struct {
		o    settings
		want string
	}{
		"default": {settings{}, `
			収入 収入/給与・賞与 収入/利子・配当 収入/その他
			食費 食費/食料品 食費/外食
			日用品
			住まい 住まい/家賃・ローン 住まい/水道・光熱 住まい/家具 住まい/家電
			通信 サブスク 交通
			車 車/ガソリン 車/駐車場 車/高速 車/点検・車検 車/保険・税 車/その他
			健康・医療 衣服・美容
			趣味・娯楽 趣味・娯楽/旅行
			教育 教育/学校 教育/塾・習い事 教育/その他
			学び 交際
			税・保険 税・保険/税・社会保険 税・保険/民間の保険
			その他 その他/特別な支出 その他/使い道不明の現金`},
		"own": {settings{tree: []major{{"食費", []string{"外食"}}, {"ペット", nil}}}, "食費 食費/外食 ペット"},
	} {
		cfg, err := load(t, c.o)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if want := strings.Fields(c.want); !slices.Equal(cfg.Categories.Tree, want) {
			t.Errorf("%s:\n got %q\nwant %q", name, cfg.Categories.Tree, want)
		}
	}
}

// Every name has exactly one meaning, and kv never guesses one.
func TestWrongNamesInSettings(t *testing.T) {
	tree := func(m ...major) settings { return settings{tree: m} }
	mapped := func(to string) settings { return settings{mapping: map[string]string{"食費/カフェ": to}} }
	changed := func(from, to string) settings { return settings{changes: map[string]string{from: to}} }
	for name, o := range map[string]settings{
		"major twice":                    tree(major{"食費", nil}, major{"食費", nil}),
		"minor twice":                    tree(major{"食費", []string{"外食", "外食"}}),
		"major without a name":           tree(major{"", nil}),
		"minor without a name":           tree(major{"食費", []string{""}}),
		"major with a slash":             tree(major{"食費/外食", nil}),
		"minor with a slash":             tree(major{"食費", []string{"外食/昼"}}),
		"none is no category":            tree(major{"none", nil}), // kv categorize uses it for "uncategorized"
		"mapped to an unknown name":      mapped("食費/カフェ"),
		"mapped to a minor name only":    mapped("外食"),
		"mapped to nothing":              mapped(""),
		"changed to an unknown name":     changed("食費/昔", "食費/カフェ"),
		"changed, but still in the tree": changed("食費/外食", "食費"),
	} {
		if _, err := load(t, o); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	if _, err := load(t, changed("食費/昔", "食費/外食")); err != nil {
		t.Errorf("a change that nothing uses any more: %v", err)
	}
}

// small is a tree with few categories, so that a test can change it.
func small() settings {
	return settings{
		tree:    []major{{"食費", []string{"食料品", "外食"}}, {"交際", nil}, {"車", []string{"その他"}}, {"その他", nil}, {"学び", nil}},
		mapping: map[string]string{"食費/カフェ": "食費/外食", "交際費/交際費": "交際"},
	}
}

// fourSources has a row in 食費/外食 from each source.
func fourSources(t *testing.T, o settings) *world {
	w := newWorld(t, o)
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}),
		cardFile("card_1", "11-26 CAFE", "11-26 DINER", "11-27 DINER"))
	w.set("11-26 DINER", "食費/外食", 1)
	w.want("10-05 CAFE: 食費/外食 (source)", "11-26 CAFE: 食費/外食 (history)",
		"11-26 DINER: 食費/外食 (user)", "11-27 DINER: 食費/外食 (rule)")
	return w
}

// A category in use never disappears without a word. One that nothing uses does.
func TestRemovedCategory(t *testing.T) {
	w := fourSources(t, small())
	without := small()
	without.tree[0].Minor = []string{"食料品"}
	without.mapping["食費/カフェ"] = "食費" // so only the choices of the user use it
	w.mustNotReopen(without, small())

	unused := small()
	unused.tree = slices.DeleteFunc(unused.tree, func(m major) bool { return m.Name == "学び" })
	unused.tree[0].Minor = []string{"外食"}
	rows := w.rows()
	w.mustReopen(unused)
	w.want(rows...)
}

// What only the mapping used is not in use any more when the mapping has changed.
func TestRemovedWithItsMapping(t *testing.T) {
	w := newWorld(t, small())
	w.load(october(me{day: "10-05", text: "CAFE", category: "食費/カフェ"}), cardFile("card_1", "11-26 CAFE"))
	without := small()
	without.tree[0].Minor = []string{"食料品"}
	without.mapping["食費/カフェ"] = "食費"
	w.mustReopen(without)
	w.want("10-05 CAFE: 食費 (source)", "11-26 CAFE: 食費 (history)")
}

// The error names the categories and how much uses them. Without a terminal it has
// only numbers.
func TestRemovedCategoryMessage(t *testing.T) {
	w := fourSources(t, small())
	w.load(cardFile("card_2", "11-28 BAKERY", "11-28 BAR"))
	w.set("11-28 BAKERY", "食費/外食", 0)
	w.set("11-28 BAR", "食費/外食", 0)
	// Now the choices of the user are 4 rows, and kv remembers 3 shops.
	numbers := func(out string) bool {
		return regexp.MustCompile(`\b4 rows\b`).MatchString(out) && regexp.MustCompile(`\b3 shops\b`).MatchString(out)
	}
	without := small()
	without.tree[0].Minor = []string{"食料品"}
	without.mapping["食費/カフェ"] = "食費"
	w.close()
	w.write(w.dir+"/kv.json", without.json(t))
	code, out := w.kv(true, "config", "check")
	if code == 0 || !strings.Contains(out, "食費/外食") || !numbers(out) {
		t.Errorf("at a terminal: exit code %d\n%s", code, out)
	}
	code, out = w.kv(false, "import", "--inbox")
	if code == 0 || strings.Contains(out, "食費") || strings.Contains(out, "外食") || !numbers(out) {
		t.Errorf("without a terminal: exit code %d\n%s", code, out)
	}
}

// A category gets another name, or becomes a part of another one.
func TestRenamedAndMerged(t *testing.T) {
	renamed := small()
	renamed.tree[0].Minor = []string{"食料品", "外で食べる"}
	renamed.mapping["食費/カフェ"] = "食費/外で食べる"
	renamed.changes = map[string]string{"食費/外食": "食費/外で食べる"}
	merged := small()
	merged.tree[0].Minor = []string{"食料品"}
	merged.mapping["食費/カフェ"] = "交際"
	merged.changes = map[string]string{"食費/外食": "交際"}
	for name, c := range map[string]struct {
		o   settings
		now string
	}{"renamed": {renamed, "食費/外で食べる"}, "merged": {merged, "交際"}} {
		t.Run(name, func(t *testing.T) {
			w := fourSources(t, small())
			want := []string{"10-05 CAFE: " + c.now + " (source)", "11-26 CAFE: " + c.now + " (history)",
				"11-26 DINER: " + c.now + " (user)", "11-27 DINER: " + c.now + " (rule)"}
			for range 2 { // the second time there is nothing left to do
				w.mustReopen(c.o)
				w.want(want...)
			}
			w.load(cardFile("card_2", "11-28 DINER", "11-28 CAFE")) // what kv remembers has the new name too
			w.want(append(want, "11-28 DINER: "+c.now+" (rule)", "11-28 CAFE: "+c.now+" (history)")...)
		})
	}
}
