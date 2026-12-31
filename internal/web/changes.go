package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/ojiman/kame-vault/internal/store"
)

// change is the last change of a category. Its number is random: a page can take back only
// the change that it shows (design §10.2).
type change struct {
	Number string
	Filled int
	stored store.CategoryChange
}

var errWrongValue = errors.New("a value that no form of kv sends")

// change is around the three changes of a row. It reads the form, and goes back to the list
// that the form is from.
func (s *site) change(f func(r *http.Request, row int64) (changed string, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		row, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			s.problem(w, http.StatusNotFound)
			return
		}
		at, ok := s.back(w, r)
		if !ok {
			return
		}
		changed, err := f(r, row)
		if err != nil {
			s.refuse(w, err)
			return
		}
		target := at.address()
		if changed != "" {
			target += "&changed=" + changed
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

// back reads from a form which list it is from.
func (s *site) back(w http.ResponseWriter, r *http.Request) (at place, ok bool) {
	if err := r.ParseForm(); err != nil {
		s.problem(w, http.StatusBadRequest)
		return at, false
	}
	at, status := s.placeOf(r.PostForm)
	if status != http.StatusOK || at.Period == "" {
		s.problem(w, max(status, http.StatusBadRequest))
		return at, false
	}
	return at, true
}

func (s *site) refuse(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNoRow):
		s.problem(w, http.StatusNotFound)
	case errors.Is(err, store.ErrTooLate):
		s.problem(w, http.StatusConflict)
	case errors.Is(err, errWrongValue), errors.Is(err, store.ErrTransfer):
		s.problem(w, http.StatusBadRequest)
	default:
		s.problem(w, http.StatusInternalServerError)
	}
}

// yesNo reads the value that a row should have. A button says which one, so the same button
// on an old page changes nothing.
func yesNo(r *http.Request) (bool, error) {
	switch r.PostForm.Get("to") {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	}
	return false, errWrongValue
}

func (s *site) changeChecked(r *http.Request, row int64) (string, error) {
	to, err := yesNo(r)
	if err != nil {
		return "", err
	}
	return "", s.store.SetChecked(row, to)
}

func (s *site) changeTotals(r *http.Request, row int64) (string, error) {
	to, err := yesNo(r)
	if err != nil {
		return "", err
	}
	return "", s.store.SetIncludeInTotals(row, to)
}

func (s *site) changeCategory(r *http.Request, row int64) (string, error) {
	category := r.PostForm.Get("category")
	switch {
	case slices.Contains(s.store.CategoryTree(), category):
	case category == noCategory:
		category = ""
	default:
		return "", errWrongValue
	}
	s.mu.Lock() // so that the last change here is the last one in the database
	defer s.mu.Unlock()
	c, err := s.store.ChangeCategory(row, category)
	if err != nil {
		return "", err
	}
	s.last = &change{Number: random(), Filled: c.Filled, stored: c}
	return s.last.Number, nil
}

// lastChange returns the last change if it has this number.
func (s *site) lastChange(number string) *change {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil || s.last.Number != number {
		return nil
	}
	return s.last
}

func (s *site) undo(w http.ResponseWriter, r *http.Request) {
	at, ok := s.back(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil || s.last.Number != r.PostForm.Get("change") {
		s.problem(w, http.StatusConflict)
		return
	}
	if err := s.store.UndoCategory(s.last.stored); err != nil {
		s.refuse(w, err)
		return
	}
	s.last = nil
	http.Redirect(w, r, at.address(), http.StatusSeeOther)
}
