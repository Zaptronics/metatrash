package console

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"

	"metatrash.com/metatrash/internal/service"
	"metatrash.com/metatrash/names"
)

// names check (0.150.0) lists the usernames and spaces already taken that
// the protected-names check (package names) would refuse today. It changes
// nothing: an admin looks at each and renames it with `users rename` or
// `spaces rename` when it is a trick, or leaves it when it is the service's
// own.

// nameFinding is one taken name the check would refuse.
type nameFinding struct {
	Kind string `json:"kind"` // username, space
	Name string `json:"name"` // username, or owner/slug
	Text string `json:"text"` // what was checked: the username, or the space's name
	Why  string `json:"why"`
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return fmt.Sprint(*l) }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

func nameFindings(users []service.AdminUser, spaces []service.AdminSpace, words []string) []nameFinding {
	var out []nameFinding
	for _, u := range users {
		if u.Username == "" {
			continue
		}
		if w := names.Contains(u.Username, words); w != "" {
			out = append(out, nameFinding{"username", u.Username, u.Username, "looks like " + w})
		} else if w := names.Is(u.Username, names.Reserved); w != "" {
			out = append(out, nameFinding{"username", u.Username, u.Username, "reserved word " + w})
		}
	}
	for _, s := range spaces {
		if s.State == "deleted" {
			continue
		}
		id := s.Owner + "/" + s.Slug
		switch {
		case names.Invisible(s.Name):
			out = append(out, nameFinding{"space", id, s.Name, "invisible characters in its name"})
		case names.Contains(s.Name, words) != "":
			out = append(out, nameFinding{"space", id, s.Name, "name looks like " + names.Contains(s.Name, words)})
		case names.Contains(s.Slug, words) != "":
			out = append(out, nameFinding{"space", id, s.Name, "address looks like " + names.Contains(s.Slug, words)})
		}
	}
	return out
}

func namesCommand(args []string) error {
	if len(args) == 0 || args[0] != "check" {
		printCommandHelp(os.Stderr, "names")
		if len(args) == 0 {
			return fmt.Errorf("names needs a subcommand")
		}
		return fmt.Errorf("unknown command %q", "names "+args[0])
	}
	flags := flag.NewFlagSet("names check", flag.ContinueOnError)
	accountsConfig := accountsConfigFlag(flags)
	asJSON := flags.Bool("json", false, "Print JSON instead of a table")
	var words stringList
	flags.Var(&words, "word", "A brand word to look for, beside Metatrash (repeatable)")
	rest, err := parseArgs(flags, args[1:])
	if err != nil {
		return err
	}
	if len(rest) != 0 {
		return fmt.Errorf("usage: metatrash %s", commandUsage["names check"])
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := service.OpenAdminDB(ctx, *accountsConfig)
	if err != nil {
		return err
	}
	defer db.Close()
	users, err := db.Users(ctx)
	if err != nil {
		return err
	}
	spaces, err := db.Spaces(ctx)
	if err != nil {
		return err
	}
	found := nameFindings(users, spaces, append([]string{"Metatrash"}, words...))
	if *asJSON {
		if found == nil {
			found = []nameFinding{}
		}
		return printJSON(found)
	}
	printNameFindings(os.Stdout, found)
	return nil
}

func printNameFindings(w io.Writer, found []nameFinding) {
	if len(found) == 0 {
		fmt.Fprintln(w, "No taken names look like the service's own.")
		return
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "KIND\tNAME\tTEXT\tWHY")
	for _, f := range found {
		fmt.Fprintf(t, "%s\t%s\t%q\t%s\n", f.Kind, f.Name, f.Text, f.Why)
	}
	t.Flush()
}
