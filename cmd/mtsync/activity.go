package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// activity (0.154.0, Dave 2026-12-22): what is happening in the space a
// folder syncs, as the website's activity line shows it: conversions, agent
// jobs (failed runs with a hint), files whose stored copy is missing, who
// else has it open. Slate Viewer's desktop app shows it the same way.

type activityItem struct {
	Kind    string `json:"kind"`
	Path    string `json:"path,omitempty"`
	Folder  string `json:"folder,omitempty"`
	State   string `json:"state"`
	Message string `json:"message"`
	Since   string `json:"since,omitempty"`
	Ahead   int    `json:"ahead,omitempty"`
	RetryAt string `json:"retryAt,omitempty"`
	Reason  string `json:"reason,omitempty"`
	From    string `json:"from,omitempty"`
	Who     string `json:"who,omitempty"`
	Action  string `json:"action,omitempty"`
	Job     string `json:"job,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

type activityAnswer struct {
	Space   string         `json:"space"`
	Docling string         `json:"docling,omitempty"`
	Items   []activityItem `json:"items"`
}

// activity asks the server, and keeps the items under the synced folder,
// with paths relative to it.
func (c *client) activity(ctx context.Context) (activityAnswer, error) {
	var out activityAnswer
	if err := c.do(ctx, "GET", "activity", nil, nil, &out); err != nil {
		if code := errorCode(err); code == "not_found" || code == "method_not_allowed" {
			return out, fmt.Errorf("%w; activity needs metatrash 0.95.9 or later on the server", err)
		}
		return out, err
	}
	kept := []activityItem{}
	for _, item := range out.Items {
		where := item.Path
		if where == "" {
			where = item.Folder
		}
		if c.prefix != "" && where != "" && !strings.HasPrefix(where, c.prefix) {
			continue
		}
		item.Path = strings.TrimPrefix(item.Path, c.prefix)
		item.Folder = strings.TrimPrefix(item.Folder, c.prefix)
		kept = append(kept, item)
	}
	out.Items = kept
	return out, nil
}

func showActivity(ctx context.Context, dir string, asJSON bool, out io.Writer) error {
	e, _, err := syncedFolder(dir)
	if err != nil {
		return err
	}
	c := folderClient(e, tokenSource(e.Server))
	answer, err := c.activity(ctx)
	if err != nil {
		return printRefusal(err, asJSON, out)
	}
	if asJSON {
		return printJSON(out, answer)
	}
	if len(answer.Items) == 0 {
		fmt.Fprintln(out, "Nothing is happening in", answer.Space)
		return nil
	}
	for _, item := range answer.Items {
		where := item.Path
		if where == "" {
			where = item.Folder
		}
		fmt.Fprintf(out, "%-10s %-9s %s: %s\n", item.Kind, item.State, where, item.Message)
		if item.Hint != "" {
			fmt.Fprintf(out, "%21s%s\n", "", item.Hint)
		}
	}
	return nil
}
