package console

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"metatrash.com/metatrash/internal/service"
)

// virtualFilesCommand is `virtual-files check|owner|claim|sweep` (0.109.0):
// virtual files' content in the bucket.
func virtualFilesCommand(args []string) error {
	if len(args) == 0 {
		printCommandHelp(os.Stderr, "virtual-files")
		return fmt.Errorf("virtual-files needs a subcommand")
	}
	name := "virtual-files " + args[0]
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	accountsConfig := accountsConfigFlag(flags)
	data := flags.String("data", "/var/lib/metatrash", "Persistent data directory")
	var asJSON, force, dryRun *bool
	switch args[0] {
	case "check", "owner":
		asJSON = flags.Bool("json", false, "Print JSON instead of a table")
	case "claim":
		force = flags.Bool("force", false, "Replace a marker naming another server")
	case "sweep":
		asJSON = flags.Bool("json", false, "Print JSON instead of a table")
		dryRun = flags.Bool("dry-run", false, "Report what the sweep would delete (required: the console never deletes)")
	default:
		printCommandHelp(os.Stderr, "virtual-files")
		return fmt.Errorf("unknown command %q", name)
	}
	rest, err := parseArgs(flags, args[1:])
	if err != nil {
		return err
	}
	only := ""
	switch {
	case (args[0] == "check" || args[0] == "sweep") && len(rest) <= 1:
		if len(rest) == 1 {
			only = rest[0]
		}
	case len(rest) == 0:
	default:
		return fmt.Errorf("usage: metatrash %s", commandUsage[name])
	}
	if dryRun != nil && !*dryRun {
		return fmt.Errorf("virtual-files sweep only reports: pass -dry-run (the server sweeps once a day by itself)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := service.OpenAdminDB(ctx, *accountsConfig)
	if err != nil {
		return err
	}
	defer db.Close()
	vf, err := db.VirtualFiles(ctx, *data)
	if err != nil {
		return err
	}
	switch args[0] {
	case "check":
		result, err := vf.Missing(ctx, only)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(result)
		}
		if len(result.Missing) > 0 {
			t := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(t, "SPACE\tPATH\tMISSING\tSIZE\tUPLOADED\tSHA256")
			for _, m := range result.Missing {
				fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%s\n", m.Space, m.Path, m.Missing, size(int(m.Size)), when(m.Uploaded), m.SHA256)
			}
			t.Flush()
		}
		for _, e := range result.Errors {
			fmt.Fprintln(os.Stderr, "not checked: "+e)
		}
		fmt.Printf("%s missing of %s in %s. Nothing was changed.\n", count(len(result.Missing), "virtual file", "virtual files"), count(result.Files, "virtual file", "virtual files"), count(result.Spaces, "space", "spaces"))
		if len(result.Errors) > 0 {
			return fmt.Errorf("%s could not be checked", count(len(result.Errors), "space", "spaces"))
		}
		return nil
	case "owner":
		owner, ok, err := vf.Owner(ctx)
		if err != nil {
			return err
		}
		allowed := vf.SweepAllowed(ctx)
		if *asJSON {
			out := map[string]any{"origin": vf.Origin(), "sweeps": allowed == nil}
			if ok {
				out["owner"] = owner
			}
			if allowed != nil {
				out["refused"] = allowed.Error()
			}
			return printJSON(out)
		}
		if ok {
			fmt.Printf("Bucket owner: %s (claimed %s)\n", owner.Origin, when(owner.ClaimedAt))
		} else {
			fmt.Println("Bucket owner: none (files/owner.json is missing)")
		}
		fmt.Printf("This server:  %s\n", vf.Origin())
		if allowed == nil {
			fmt.Println("The daily sweep deletes unused content from this bucket.")
		} else {
			fmt.Println("The daily sweep deletes nothing: " + allowed.Error())
		}
		return nil
	case "claim":
		owner, err := vf.Claim(ctx, *force)
		if err != nil {
			return err
		}
		fmt.Printf("The bucket belongs to %s (claimed %s); this server's daily sweep may delete from it.\n", owner.Origin, when(owner.ClaimedAt))
		return nil
	default: // sweep -dry-run
		plan, allowed, err := vf.SweepPlan(ctx, only)
		if err != nil {
			return err
		}
		if *asJSON {
			out := map[string]any{"sweeps": allowed == nil, "spaces": plan}
			if allowed != nil {
				out["refused"] = allowed.Error()
			}
			return printJSON(out)
		}
		total, bytes := 0, int64(0)
		if len(plan) > 0 {
			t := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(t, "SPACE\tWOULD REMOVE\tOF\tSIZE")
			for _, p := range plan {
				fmt.Fprintf(t, "%s\t%d\t%d\t%s\n", p.Space, p.Remove, p.Objects, size(int(p.Bytes)))
				total += p.Remove
				bytes += p.Bytes
			}
			t.Flush()
		}
		fmt.Printf("Dry run: the sweep would remove %s (%s). Nothing was deleted.\n", count(total, "object", "objects"), size(int(bytes)))
		if allowed != nil {
			fmt.Println("This server's sweep is refused, so it deletes nothing: " + allowed.Error())
		}
		return nil
	}
}

func when(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.UTC().Format("2006-01-02 15:04Z")
}
