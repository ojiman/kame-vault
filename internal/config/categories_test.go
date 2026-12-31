package config

import (
	"strings"
	"testing"
)

// All problems are listed at once, with the name that is wrong.
func TestCategoryProblems(t *testing.T) {
	_, err := parse([]byte(`{
		"categories": [{"name": "Food", "minor": ["Out ", "Out/Lunch"]}, {"name": " "}, {"name": "none"}, {"name": "未分類"}],
		"source_categories": {"mf_me": {"A/B": "Food/Cafe"}},
		"category_changes": {"Old": "Food/Gone"}
	}`))
	if err == nil {
		t.Fatal("not refused")
	}
	for _, want := range []string{`"Food/Out "`, `"Out/Lunch"`, `" "`, `"A/B": there is no category "Food/Cafe"`, `no category "Food/Gone"`,
		`"none" means uncategorized`, `"未分類" means uncategorized`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s is missing in:\n%v", want, err)
		}
	}
}

// Two minor categories may have the same name in different major ones.
func TestSameMinorName(t *testing.T) {
	c, err := parse([]byte(`{"categories": [{"name": "Car", "minor": ["Other"]}, {"name": "School", "minor": ["Other"]}, {"name": "Other"}]}`))
	if err != nil || strings.Join(c.Categories.Tree, " ") != "Car Car/Other School School/Other Other" {
		t.Errorf("%v, %v", c, err)
	}
}
