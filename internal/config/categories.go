package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Categories is the category tree and what the user says about it (design §6.7,
// §6.10, §9). A category is always written with its full name: "major/minor", or
// "major".
type Categories struct {
	Tree    []string                     // full names, each major category before its minor ones
	Sources map[string]map[string]string // plugin ID → category in the file → full name
	Changes map[string]string            // old full name → full name in the tree
}

type majorCategory struct {
	Name  string   `json:"name"`
	Minor []string `json:"minor"`
}

// defaultTree is the tree without "categories" in kv.json (design §6.10).
var defaultTree = []majorCategory{
	{"収入", []string{"給与・賞与", "利子・配当", "その他"}},
	{"食費", []string{"食料品", "外食"}},
	{"日用品", nil},
	{"住まい", []string{"家賃・ローン", "水道・光熱", "家具", "家電"}},
	{"通信", nil},
	{"サブスク", nil},
	{"交通", nil},
	{"車", []string{"ガソリン", "駐車場", "高速", "点検・車検", "保険・税", "その他"}},
	{"健康・医療", nil},
	{"衣服・美容", nil},
	{"趣味・娯楽", []string{"旅行"}},
	{"教育", []string{"学校", "塾・習い事", "その他"}},
	{"学び", nil},
	{"交際", nil},
	{"税・保険", []string{"税・社会保険", "民間の保険"}},
	{"その他", []string{"特別な支出", "使い道不明の現金"}},
}

// newCategories checks all names. A nil tree is the default one.
func newCategories(tree []majorCategory, sources map[string]map[string]string, changes map[string]string) (Categories, error) {
	if tree == nil {
		tree = defaultTree
	}
	c := Categories{Sources: sources, Changes: changes}
	var errs []error
	problem := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	add := func(name, full string) {
		switch {
		case strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name:
			problem("categories: a name is empty, or starts or ends with a space: %q", full)
		case strings.Contains(name, "/"):
			problem("categories: a name cannot have a slash: %q", name)
		case full == "none" || full == "未分類":
			problem("categories: %q means uncategorized, so it cannot be a name", full)
		case slices.Contains(c.Tree, full):
			problem("categories: %q is there twice", full)
		}
		c.Tree = append(c.Tree, full)
	}
	for _, m := range tree {
		add(m.Name, m.Name)
		for _, minor := range m.Minor {
			add(minor, m.Name+"/"+minor)
		}
	}
	for plugin, mapping := range sources {
		for from, to := range mapping {
			if !slices.Contains(c.Tree, to) {
				problem("source_categories, %s, %q: there is no category %q", plugin, from, to)
			}
		}
	}
	for from, to := range changes {
		if slices.Contains(c.Tree, from) {
			problem("category_changes: %q is still in the tree", from)
		}
		if !slices.Contains(c.Tree, to) {
			problem("category_changes: there is no category %q", to)
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return c, errors.Join(errs...)
}
