// Package cli is the kv command line (design §11).
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ojiman/kame-vault/internal/config"
	"github.com/ojiman/kame-vault/internal/importer"
	"github.com/ojiman/kame-vault/internal/migrate"
	"github.com/ojiman/kame-vault/internal/money"
	"github.com/ojiman/kame-vault/internal/store"
	"github.com/ojiman/kame-vault/pluginkit"
)

// Env is everything the commands use from outside.
type Env struct {
	DataDir        string
	Terminal       bool // a person is at an interactive terminal
	Plugins        []pluginkit.Plugin
	Stdin          io.Reader // the answers of the person; nil = no answer
	Stdout, Stderr io.Writer
	Context        context.Context // ends kv serve; nil = Ctrl-C ends it
}

const usage = `kv keeps household accounts on your own computer.

  kv import [--plugin <id>] [--again] [--dry-run] <file>...
        import statement files
  kv import --inbox [--dry-run]
        import every file in the inbox folder and move it to the archive
  kv matched list [<batch>]
        show rows that were not added, because an equal row is stored
  kv matched add <batch>:<line>
        add such a row as a separate purchase
  kv review [--all]
        show what has no category yet, one line for each shop
  kv categorize <row> <category>
        set the category of a row, for example 食費/外食, or none
  kv transfer <row> [--only] [--off]
        mark a bank row and all others like it as transfers between your accounts;
        --only: this row alone, --off: take the mark back
  kv transfer
        show which rows kv marks as transfers
  kv serve [--addr 127.0.0.1:8080]
        show your transactions in the browser of this computer, until Ctrl-C
  kv web-key show
        show the key that the page asks for
  kv web-key reset
        make a new key; every browser has to log in again
  kv migrate confirm
        confirm that the last Money Forward ME file is complete
  kv verify mf_me <folder>
        compare the database with the Money Forward ME files in a folder
  kv config check
        check kv.json

The data folder is set by KV_DATA_DIR.
`

// errUsage means that the command line itself is wrong.
type errUsage struct{ error }

// errPublic is an error without names of accounts, files, or folders.
type errPublic struct{ error }

// errShown means that the output already says what went wrong.
var errShown = errors.New("already shown")

// Run runs one command and returns the exit code: 0 only if all of it worked.
func Run(args []string, env Env) int {
	err := run(args, env)
	var refusal store.Refusal
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errShown):
		return 1
	case errors.As(err, &errUsage{}):
		fmt.Fprintf(env.Stderr, "kv: %s\n\n%s", clean(err.Error()), usage)
		return 2
	case !env.Terminal && errors.As(err, &refusal) && refusal.Public != "":
		err = errors.New(refusal.Public)
	case !env.Terminal && !errors.As(err, &errPublic{}):
		err = errors.New("kv stopped because of a problem with the data folder; run this command at a terminal to see it")
	}
	for line := range strings.SplitSeq(err.Error(), "\n") {
		fmt.Fprintf(env.Stderr, "kv: %s\n", clean(line))
	}
	return 1
}

func run(args []string, env Env) error {
	command := strings.Join(args[:min(len(args), 2)], " ")
	switch {
	case len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h":
		fmt.Fprint(env.Stdout, usage)
		return nil
	case args[0] == "import":
		return runImport(args[1:], env)
	case command == "matched list" && len(args) <= 3:
		return matchedList(args[2:], env)
	case command == "matched add" && len(args) == 3:
		return matchedAdd(args[2], env)
	case args[0] == "review" && (len(args) == 1 || len(args) == 2 && args[1] == "--all"):
		return review(len(args) == 2, env)
	case args[0] == "categorize" && len(args) == 3:
		return categorize(args[1], args[2], env)
	case args[0] == "transfer":
		return transfer(args[1:], env)
	case command == "migrate confirm" && len(args) == 2:
		return migrateConfirm(env)
	case command == "verify mf_me" && len(args) == 3:
		return verify(args[2], env)
	case command == "config check" && len(args) == 2:
		return configCheck(env)
	case args[0] == "serve":
		return serve(args[1:], env)
	case (command == "web-key show" || command == "web-key reset") && len(args) == 2:
		return webKey(args[1] == "reset", env)
	}
	return errUsage{errors.New("unknown command, or wrong number of arguments")}
}

// needsPerson stops commands that show or decide something (design §8). An agent
// or a script has no terminal.
func needsPerson(env Env) error {
	if !env.Terminal {
		return errPublic{errors.New("this command is for a person at a terminal")}
	}
	return nil
}

func open(env Env) (*store.Store, error) {
	_, s, err := openWithSettings(env)
	return s, err
}

func openWithSettings(env Env) (*config.Config, *store.Store, error) {
	if err := needsDataDir(env); err != nil {
		return nil, nil, err
	}
	cfg, err := config.Load(env.DataDir)
	if err != nil {
		return nil, nil, err
	}
	s, err := store.Open(env.DataDir, cfg)
	return cfg, s, err
}

func needsDataDir(env Env) error {
	if env.DataDir == "" {
		return errPublic{errors.New("set KV_DATA_DIR to your data folder first")}
	}
	return nil
}

func runImport(args []string, env Env) error {
	o := importer.Options{Plugins: env.Plugins}
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Run prints the error
	inbox := flags.Bool("inbox", false, "")
	flags.StringVar(&o.PluginID, "plugin", "", "")
	flags.BoolVar(&o.Again, "again", false, "")
	flags.BoolVar(&o.DryRun, "dry-run", false, "")
	// The flag package stops at the first file, but flags may come after it.
	var files []string
	for {
		if err := flags.Parse(args); err != nil {
			return errUsage{err}
		}
		if flags.NArg() == 0 {
			break
		}
		files = append(files, flags.Arg(0))
		args = flags.Args()[1:]
	}
	switch {
	case *inbox && (len(files) > 0 || o.PluginID != "" || o.Again):
		return errUsage{errors.New("--inbox takes no files, no --plugin, and no --again")}
	case !*inbox && len(files) == 0:
		return errUsage{errors.New("import what? Give files, or --inbox")}
	}
	if !*inbox {
		if err := needsPerson(env); err != nil {
			return err
		}
	}

	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	var reports []importer.FileReport
	if *inbox {
		reports, err = importer.Inbox(s, o)
	} else {
		reports, err = importer.Files(s, files, o)
	}
	refused := false
	for _, r := range reports {
		printReport(env.Stdout, r, o.DryRun, env.Terminal)
		if err := printTransfers(env.Stdout, r.Transfers, env.Terminal && !o.DryRun); err != nil {
			return err
		}
		refused = refused || r.Status == importer.Refused
	}
	if err == nil && !o.DryRun {
		if err = printNotInFinal(env.Stdout, s, env.Terminal); err == nil {
			err = printBalances(env.Stdout, s, env.Terminal)
		}
		if err == nil {
			err = printUncategorized(env.Stdout, s)
		}
	}
	switch {
	case err != nil:
		return err
	case refused:
		return errShown
	case len(reports) == 0:
		fmt.Fprintln(env.Stdout, "The inbox is empty.")
	}
	return nil
}

// printNotInFinal says for each payment month how many card rows are not in its final
// file. Only a person sees which ones.
func printNotInFinal(w io.Writer, s *store.Store, person bool) error {
	txs, err := s.NotInFinal()
	for len(txs) > 0 && err == nil {
		month := txs[0].StatementMonth
		n := slices.IndexFunc(txs, func(t store.Transaction) bool { return t.StatementMonth != month })
		if n < 0 {
			n = len(txs)
		}
		fmt.Fprintf(w, "%s: %d stored card rows are not in the final file: cancelled, moved to another month, or changed\n", month, n)
		for _, t := range txs[:n] {
			if person && err == nil {
				err = printRow(w, t, "")
			}
		}
		txs = txs[n:]
	}
	return err
}

// printBalances says where the stored rows do not fit the balances of the bank (design
// §6.6). Only a person sees the accounts, the days, and the difference.
func printBalances(w io.Writer, s *store.Store, person bool) error {
	checks, err := s.CheckBalances()
	if err != nil {
		return err
	}
	places := 0
	for _, c := range checks {
		places += len(c.Gaps)
	}
	if places > 0 {
		fmt.Fprintf(w, "%d places where the stored bank rows do not fit the balances: a row is missing, there twice, or wrong\n", places)
	}
	if !person {
		return nil
	}
	for _, c := range checks {
		for _, g := range c.Gaps {
			amount, err := money.Format(g.Difference)
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "  [%s] after %s up to %s: %s is not in the rows\n", clean(c.Account), g.After, g.To, amount)
		}
		if c.To == (pluginkit.Date{}) {
			fmt.Fprintf(w, "  [%s] no rows are checked against the balances yet\n", clean(c.Account))
		} else {
			fmt.Fprintf(w, "  [%s] rows checked against the balances: after %s up to %s\n", clean(c.Account), c.After, c.To)
		}
	}
	return nil
}

// printTransfers says which new rows kv marked, because it remembers them.
func printTransfers(w io.Writer, rows []store.Transaction, person bool) error {
	if len(rows) == 0 {
		return nil
	}
	fmt.Fprintf(w, "  %d marked as transfers, so they are in no total\n", len(rows))
	for _, t := range rows {
		if person {
			if err := printRow(w, t, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func transfer(args []string, env Env) error {
	flags := flag.NewFlagSet("transfer", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	only, off := flags.Bool("only", false, ""), flags.Bool("off", false, "")
	var rows []string
	for {
		if err := flags.Parse(args); err != nil {
			return errUsage{err}
		}
		if flags.NArg() == 0 {
			break
		}
		rows = append(rows, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(rows) > 1 || len(rows) == 0 && (*only || *off) {
		return errUsage{errors.New("kv transfer takes one row")}
	}
	if err := needsPerson(env); err != nil {
		return err
	}
	if len(rows) == 0 {
		return transfers(env)
	}
	id, err := strconv.ParseInt(rows[0], 10, 64)
	if err != nil {
		return errUsage{errors.New("the row is a number from kv review or from the page")}
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	shown, err := s.TransferRows(id, !*off, *only)
	if err != nil {
		return err
	}
	for _, t := range shown {
		if err := printRow(env.Stdout, t, ""); err != nil {
			return err
		}
	}
	if *off {
		fmt.Fprintf(env.Stdout, "%d rows will not be transfers any more. ", len(shown))
	} else {
		fmt.Fprintf(env.Stdout, "%d rows will be transfers, so they are in no total. ", len(shown))
	}
	if !*only {
		fmt.Fprint(env.Stdout, "Later rows like these too. ")
	}
	fmt.Fprint(env.Stdout, "Is that right? [y/N] ")
	answer := ""
	if env.Stdin != nil {
		answer, _ = bufio.NewReader(env.Stdin).ReadString('\n') // no answer is a no
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		fmt.Fprintln(env.Stdout, "Nothing was changed. For one row alone, add --only.")
		return nil
	}
	if err := s.MarkTransfer(id, !*off, *only, shown); err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, "Done.")
	return nil
}

func transfers(env Env) error {
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	list, err := s.Transfers()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(env.Stdout, "kv remembers no transfers.")
	}
	for _, l := range list {
		if err := printRow(env.Stdout, l.Newest, fmt.Sprintf("  (%d rows marked)", l.Rows)); err != nil {
			return err
		}
	}
	return nil
}

// printRow shows a row to a person, with its number first.
func printRow(w io.Writer, t store.Transaction, after string) error {
	amount, err := money.Format(t.Amount)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%6d  %s  %s  %s  [%s]%s\n", t.ID, t.Date, amount, clean(t.Description), clean(t.Account), after)
	return nil
}

func printUncategorized(w io.Writer, s *store.Store) error {
	r, err := s.Review()
	if err != nil {
		return err
	}
	rows := 0
	for _, g := range r.Groups {
		rows += g.Rows
	}
	if rows > 0 {
		fmt.Fprintf(w, "%d rows in the totals have no category; kv review shows them\n", rows)
	}
	return nil
}

// printReport shows file names, lines, and counts, never amounts or descriptions.
// Only a person also sees names of accounts and what the plugin wrote.
func printReport(w io.Writer, r importer.FileReport, dryRun, person bool) {
	line := func(format string, args ...any) { fmt.Fprintf(w, "  "+format+"\n", args...) }
	fmt.Fprintf(w, "%s: ", clean(r.File))
	switch r.Status {
	case importer.Refused:
		fmt.Fprintln(w, "REFUSED, nothing was stored")
		if person {
			line("%s", clean(r.Reason))
		} else {
			line("%s", clean(r.PublicReason))
		}
	case importer.AlreadyImported:
		fmt.Fprintln(w, "already imported, nothing to do")
	default:
		if dryRun {
			fmt.Fprintln(w, "dry run, nothing was stored")
		} else {
			fmt.Fprintf(w, "imported as batch %d\n", r.Batch)
		}
		line("%d new", r.Inserted)
		if r.AlreadyStored > 0 {
			line("%d already stored", r.AlreadyStored)
		}
		if r.Different > 0 {
			line("%d different from what is stored; the stored rows stay as they are. Lines: %s",
				r.Different, strings.Trim(fmt.Sprint(r.DifferentLines), "[]"))
		}
		if r.SkippedByCutover > 0 {
			line("%d skipped, because of the migration cutover", r.SkippedByCutover)
		}
		if n := len(r.OtherBalances); n > 0 {
			line("%d balances are not the same as in another file; the first ones stay. Lines: %s",
				n, strings.Trim(fmt.Sprint(r.OtherBalances), "[]"))
		}
		if r.NotConverted > 0 {
			line("%d in foreign money without an exchange rate; they are not in the totals", r.NotConverted)
		}
	}
	account := func(id string) string {
		if person {
			return "account " + clean(id)
		}
		return "one account" // its ID is not for an AI
	}
	for _, g := range r.Gaps {
		if person {
			line("MISSING DAYS: %s has no file for %s to %s; download it and import it", account(g.Account), g.Days.From, g.Days.To)
		} else {
			line("MISSING DAYS: %s has days that no file has; an import at a terminal says which", account(g.Account))
		}
	}
	for _, id := range r.Unchecked {
		line("note: the files of %s do not say which days they cover, so kv cannot see if a later file is missing", account(id))
	}
	for _, warning := range r.Warnings {
		line("note: %s", clean(warning))
	}
	if person {
		for _, text := range r.FromPlugin {
			line("the plugin says: %s", clean(text))
		}
	}
}

func matchedList(args []string, env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	only := int64(0)
	if len(args) == 1 {
		n, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || n < 1 {
			return errUsage{errors.New("the batch is a number from the import report")}
		}
		only = n
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	rows, err := s.Matched()
	if err != nil {
		return err
	}
	shown := 0
	for _, m := range rows {
		if only != 0 && m.Batch != only {
			continue
		}
		amount, err := money.Format(m.Amount)
		if err != nil {
			return err
		}
		state := fmt.Sprintf("%d stored", m.Stored)
		if m.Added {
			state += ", this one was added"
		}
		fmt.Fprintf(env.Stdout, "%d:%d  %s  %s  %s  [%s, %s]  %s\n",
			m.Batch, m.Line, m.Date, amount, clean(m.Description), clean(m.Account), clean(m.File), state)
		shown++
	}
	if shown == 0 {
		fmt.Fprintln(env.Stdout, "There are no such rows.")
	}
	return nil
}

func matchedAdd(arg string, env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	b, l, _ := strings.Cut(arg, ":")
	batch, err1 := strconv.ParseInt(b, 10, 64)
	line, err2 := strconv.Atoi(l)
	if err1 != nil || err2 != nil {
		return errUsage{errors.New("the row is <batch>:<line>, as shown by kv matched list")}
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	rows, err := s.Matched()
	if err != nil {
		return err
	}
	for _, m := range rows {
		if m.Batch == batch && m.Line == line && !m.Added {
			fmt.Fprintf(env.Stdout, "Equal rows stored before: %d\n", m.Stored)
		}
	}
	if err := s.AddMatched(batch, line); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Added %d:%d as a separate purchase.\n", batch, line)
	marked, err := s.MarkedRow(batch, line)
	if err == nil {
		err = printTransfers(env.Stdout, marked, true)
	}
	if err != nil {
		return err
	}
	return printBalances(env.Stdout, s, true)
}

// reviewLines is how many shops kv review shows without --all.
const reviewLines = 20

func review(all bool, env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	r, err := s.Review()
	if err != nil {
		return err
	}
	if len(r.Groups) == 0 {
		fmt.Fprintln(env.Stdout, "Every row that counts in totals has a category.")
		return nil
	}
	shown := r.Groups
	if !all {
		shown = shown[:min(len(shown), reviewLines)]
	}
	for _, g := range shown {
		count := ""
		if g.Rows > 1 {
			count = fmt.Sprintf("  (%d rows)", g.Rows)
		}
		if err := printRow(env.Stdout, g.Newest, count); err != nil {
			return err
		}
	}
	if n := len(r.Groups) - len(shown); n > 0 {
		fmt.Fprintf(env.Stdout, "and %d more; kv review --all shows them\n", n)
	}
	fmt.Fprintln(env.Stdout, "\nTo set one: kv categorize <first number of the line> <category>")
	if len(r.Unmapped) > 0 {
		fmt.Fprintln(env.Stdout, "\nNot in source_categories in kv.json:")
		for _, c := range r.Unmapped {
			fmt.Fprintf(env.Stdout, "  %s\n", clean(c))
		}
	}
	return nil
}

func categorize(row, category string, env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	id, err := strconv.ParseInt(row, 10, 64)
	if err != nil {
		return errUsage{errors.New("the row is the first number in a line of kv review")}
	}
	switch category {
	case "": // for example an empty variable in a shell
		return errUsage{errors.New("the category is empty; to set a row to uncategorized, write none")}
	case "none":
		category = ""
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	filled, err := s.Categorize(id, category)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Done. Other rows that got the same category: %d\n", filled)
	return nil
}

func migrateConfirm(env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	c, err := migrate.Confirm(s)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, `Confirmed: %s was exported on %s or later, so it has all of the ME period %s.
From %s on, only the new files count. After the next import this cannot be changed.
If the file is older than that, export it again, put it in the inbox, and run this again.
`, clean(c.File), c.Date, c.Cutover, c.Date)
	return nil
}

// verify writes only periods and counts to the standard output, so that the user can
// show it to others. Errors go to the other output: they can have names.
func verify(folder string, env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	s, err := open(env)
	if err != nil {
		return err
	}
	defer s.Close()
	results, err := migrate.Verify(s, folder)
	if err != nil {
		return err
	}
	same := true
	for _, r := range results {
		name := r.Period
		if name == "" {
			name = "asset history"
		}
		if r.Same() {
			fmt.Fprintf(env.Stdout, "%s: ok\n", name)
			continue
		}
		same = false
		fmt.Fprintf(env.Stdout, "%s: DIFFERENT: %d missing, %d extra, %d changed\n", name, r.Missing, r.Extra, r.Changed)
	}
	if !same {
		return errShown
	}
	return nil
}

func configCheck(env Env) error {
	if err := needsPerson(env); err != nil {
		return err
	}
	cfg, s, err := openWithSettings(env) // also compares the settings with the stored rows
	if err != nil {
		return err
	}
	defer s.Close()
	fmt.Fprintln(env.Stdout, "kv.json is fine.")
	if !cfg.HasCheckDate() {
		fmt.Fprintln(env.Stdout, "note: "+noCheckDate)
	}
	return nil
}

// clean removes control characters. A text from a file must not be able to send
// commands to the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
}
