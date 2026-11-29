package resources

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/episki/episki-cli/internal/appapi"
	"github.com/episki/episki-cli/internal/auth"
	"github.com/spf13/cobra"
)

// Commands backed by episki app routes rather than PostgREST: evidence
// integrity, work-item comment threads, and recurring work.

// ── evidence verify ─────────────────────────────────────────────────────────

func evidenceVerifyCmd(rf *auth.RootFlags) *cobra.Command {
	var (
		version int
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "verify <id>",
		Short: "Verify an evidence version against episki's tamper-evident ledger",
		Long: "Recomputes every link for one version of an evidence record: its file and\n" +
			"payload digests, the ledger entry that recorded it, the Merkle proofs into\n" +
			"the signed checkpoint that sealed it, the checkpoint's Ed25519 signature and\n" +
			"chain, and its RFC 3161 timestamp.\n\n" +
			"Status is sealed (every link verified), pending (recorded and consistent,\n" +
			"not yet in a checkpoint; checkpoints run daily) or mismatch (a link failed).\n" +
			"Exits non-zero on mismatch. --json returns the full proof material, enough\n" +
			"for an auditor to re-verify offline.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isUUID(args[0]) {
				return fmt.Errorf("%q is not an evidence id (UUID)", args[0])
			}
			c, err := connect(cmd.Context(), rf)
			if err != nil {
				return err
			}
			if _, err := c.requireWorkspace(); err != nil {
				return err
			}
			raw, err := appapi.EvidenceIntegrity(cmd.Context(), c.cfg.AppURL, c.cred.Token, args[0], version)
			if err != nil {
				return err
			}
			var report struct {
				Version int    `json:"version"`
				Status  string `json:"status"`
				Checks  []struct {
					ID     string `json:"id"`
					OK     bool   `json:"ok"`
					Detail string `json:"detail"`
				} `json:"checks"`
			}
			if err := json.Unmarshal(raw, &report); err != nil {
				return fmt.Errorf("decode integrity report: %w", err)
			}
			if jsonOut {
				if err := printJSON(raw); err != nil {
					return err
				}
			} else {
				w := cmd.OutOrStdout()
				fmt.Fprintf(w, "Evidence %s, version %d: %s\n", args[0], report.Version, report.Status)
				for _, ch := range report.Checks {
					mark := "ok  "
					if !ch.OK {
						mark = "FAIL"
					}
					fmt.Fprintf(w, "  %s %-16s %s\n", mark, ch.ID, ch.Detail)
				}
			}
			if report.Status == "mismatch" {
				return errors.New("integrity check failed")
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&version, "version", 0, "Version to verify (default: the current version)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Emit the full report, including proofs, as JSON")
	return cmd
}

// ── work-item comments ──────────────────────────────────────────────────────

// workItemID resolves an id or ref to the work item's id.
func workItemID(c *conn, ws, arg string) (string, error) {
	raw, _, err := workItemQuery(c, ws, arg, "id").Execute()
	if err != nil {
		return "", notFoundErr(err, "work item", arg)
	}
	var item struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return "", fmt.Errorf("decode work item: %w", err)
	}
	return item.ID, nil
}

func threadID(raw json.RawMessage) (string, error) {
	var t struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &t); err != nil || t.ID == "" {
		return "", errors.New("decode thread: no id")
	}
	return t.ID, nil
}

func workItemCommentsCmd(rf *auth.RootFlags) *cobra.Command {
	var lf listFlags
	cmd := &cobra.Command{
		Use:   "comments <id|ref>",
		Short: "Show a work item's comment thread",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := connect(ctx, rf)
			if err != nil {
				return err
			}
			ws, err := c.requireWorkspace()
			if err != nil {
				return err
			}
			id, err := workItemID(c, ws, args[0])
			if err != nil {
				return err
			}
			thread, err := appapi.ThreadForWorkItem(ctx, c.cfg.AppURL, c.cred.Token, id, false)
			if err != nil {
				return err
			}
			msgs := json.RawMessage("[]")
			if thread != nil {
				tid, err := threadID(thread)
				if err != nil {
					return err
				}
				if msgs, err = appapi.ThreadMessages(ctx, c.cfg.AppURL, c.cred.Token, tid, lf.limit); err != nil {
					return err
				}
			}
			if lf.jsonOut {
				return printJSON(msgs)
			}
			var rows []map[string]any
			if err := json.Unmarshal(msgs, &rows); err != nil {
				return fmt.Errorf("decode messages: %w", err)
			}
			if len(rows) == 0 {
				fmt.Fprintln(cmd.ErrOrStderr(), "No comments yet.")
				return nil
			}
			w := cmd.OutOrStdout()
			for _, m := range rows {
				fmt.Fprintf(w, "── %s  %s (%s)\n", field(m, "created_at"), field(m, "author_id"), field(m, "channel"))
				// The body verbatim: field() formats table cells and would turn
				// a comment that is just a timestamp into a date.
				body, _ := m["body"].(string)
				fmt.Fprintln(w, strings.TrimSpace(body))
				fmt.Fprintln(w)
			}
			return nil
		},
	}
	addListFlags(cmd, &lf)
	return cmd
}

func workItemCommentCmd(rf *auth.RootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "comment <id|ref> <markdown|->",
		Short: "Comment on a work item as yourself (- reads the comment from stdin)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := commentBody(args[1], cmd.InOrStdin())
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			c, err := connect(ctx, rf)
			if err != nil {
				return err
			}
			ws, err := c.requireWorkspace()
			if err != nil {
				return err
			}
			id, err := workItemID(c, ws, args[0])
			if err != nil {
				return err
			}
			thread, err := appapi.ThreadForWorkItem(ctx, c.cfg.AppURL, c.cred.Token, id, true)
			if err != nil {
				return err
			}
			tid, err := threadID(thread)
			if err != nil {
				return err
			}
			msg, err := appapi.PostThreadMessage(ctx, c.cfg.AppURL, c.cred.Token, tid, body)
			if err != nil {
				return err
			}
			var m struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(msg, &m)
			fmt.Fprintf(os.Stderr, "Commented on %s (message %s)\n", args[0], m.ID)
			return nil
		},
	}
}

// maxCommentChars is core's limit on a message body (z.string().max(50000)).
const maxCommentChars = 50000

// commentBody reads the comment from the argument or stdin ("-"). Length is
// checked on the raw input, before trimming: reading stdin stops at the
// limit, so trimming first could pass a cut-off comment as a complete one.
func commentBody(arg string, stdin io.Reader) (string, error) {
	body := arg
	if arg == "-" {
		// A character is at most 4 bytes in UTF-8, so this reads enough to
		// tell an over-long comment from one at the limit.
		b, err := io.ReadAll(io.LimitReader(stdin, 4*maxCommentChars+1))
		if err != nil {
			return "", err
		}
		body = string(b)
	}
	if utf8.RuneCountInString(body) > maxCommentChars {
		return "", fmt.Errorf("comment is longer than %d characters", maxCommentChars)
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return "", errors.New("empty comment")
	}
	return body, nil
}

// ── recurring work ──────────────────────────────────────────────────────────

func recurringCmd(rf *auth.RootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "recurring",
		Aliases: []string{"schedules"},
		Short:   "Recurring work: schedules that create work items",
	}
	cmd.AddCommand(recurringListCmd(rf), recurringRunCmd(rf))
	return cmd
}

func recurringListCmd(rf *auth.RootFlags) *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recurring-work schedules in the active workspace",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect(cmd.Context(), rf)
			if err != nil {
				return err
			}
			if _, err := c.requireWorkspace(); err != nil {
				return err
			}
			rows, counts, err := appapi.RecurringList(cmd.Context(), c.cfg.AppURL, c.cred.Token)
			if err != nil {
				return err
			}
			var list []map[string]any
			if err := json.Unmarshal(rows, &list); err != nil {
				return fmt.Errorf("decode schedules: %w", err)
			}
			for _, r := range list {
				id, _ := r["id"].(string)
				r["items"] = float64(counts[id])
			}
			merged, err := json.Marshal(list)
			if err != nil {
				return err
			}
			return printList(merged, []column{
				{"id", "id"}, {"name", "name"}, {"kind", "kind"}, {"schedule", "schedule"},
				{"active", "active"}, {"next run", "next_run_at"}, {"last run", "last_run_at"}, {"items", "items"},
			}, jsonOut)
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Emit JSON")
	return cmd
}

func recurringRunCmd(rf *auth.RootFlags) *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "run <id>",
		Short: "Create a schedule's work item now (the scheduled run still happens)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isUUID(args[0]) {
				return fmt.Errorf("%q is not a schedule id (UUID) — see `episki recurring list`", args[0])
			}
			c, err := connect(cmd.Context(), rf)
			if err != nil {
				return err
			}
			if _, err := c.requireWorkspace(); err != nil {
				return err
			}
			raw, err := appapi.RecurringRun(cmd.Context(), c.cfg.AppURL, c.cred.Token, args[0])
			if err != nil {
				return err
			}
			if jsonOut {
				return printJSON(raw)
			}
			var out struct {
				WorkItem map[string]any `json:"work_item"`
			}
			if err := json.Unmarshal(raw, &out); err != nil || out.WorkItem == nil {
				return printJSON(raw)
			}
			fmt.Fprintf(os.Stderr, "Created %s %s (%s)\n",
				field(out.WorkItem, "ref"), field(out.WorkItem, "name"), field(out.WorkItem, "id"))
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Emit JSON")
	return cmd
}
