package resources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"github.com/episki/episki-cli/internal/appapi"
	"github.com/episki/episki-cli/internal/auth"
	"github.com/spf13/cobra"
	"github.com/supabase-community/postgrest-go"
)

// stackLabelRe mirrors core's TERRAFORM_STACK_LABEL_RE (also the table's
// CHECK): no ':' (it separates the label from a resource address), no spaces.
var stackLabelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)

// terraformTerminal are the upload statuses a --wait stops on.
var terraformTerminal = map[string]bool{
	"completed": true, "failed": true, "superseded": true, "expired": true,
}

const terraformUploadSelect = "id,stack_label,status,format,terraform_version,resource_count," +
	"mapped_count,created_count,removed_count,skipped_count,no_id_count,error,size_bytes," +
	"created_at,completed_at,updated_at"

func terraformCmd(rf *auth.RootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "terraform",
		Aliases: []string{"tf"},
		Short:   "Push Terraform state into the asset inventory",
	}
	cmd.AddCommand(terraformPushCmd(rf))
	cmd.AddCommand(terraformUploadsCmd(rf))
	return cmd
}

func terraformPushCmd(rf *auth.RootFlags) *cobra.Command {
	var (
		stack, file, server string
		wait, jsonOut       bool
		waitTimeout         time.Duration
	)
	cmd := &cobra.Command{
		Use:   "push --stack <label> --file <path|->",
		Short: "Upload a Terraform state so its resources join the asset inventory",
		Long: "Uploads a Terraform state to the active workspace. Its resources join the\n" +
			"asset inventory, merged with what your cloud integrations find, and episki\n" +
			"shows drift between what Terraform declares and what the cloud has.\n\n" +
			"Accepts a raw state (terraform.tfstate, format version 4) or the JSON of\n" +
			"`terraform show -json` (of the state or of a saved plan). Uploads with the\n" +
			"same --stack label replace each other's resources. The file is deleted as\n" +
			"soon as it is parsed; only addresses, types, providers, ids, names, regions\n" +
			"and tags of mapped resources are kept.\n\n" +
			"  terraform show -json > state.json && episki terraform push --stack prod/network --file state.json\n" +
			"  terraform show -json | episki terraform push --stack prod/network --file - --wait",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !stackLabelRe.MatchString(stack) {
				return fmt.Errorf("invalid --stack %q: use letters, digits, '.', '_', '-' or '/' (at most 100 characters, starting with a letter or digit)", stack)
			}
			if file == "" {
				return errors.New("--file is required (a path, or - for stdin)")
			}
			ctx := cmd.Context()
			c, err := connect(ctx, rf)
			if err != nil {
				return err
			}
			if _, err := c.requireWorkspace(); err != nil {
				return err
			}
			appURL := c.cfg.AppURL
			if server != "" {
				appURL = server
			}

			data, err := readStateFile(file, cmd.InOrStdin())
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			checksum := hex.EncodeToString(sum[:])
			size := int64(len(data))

			// Reading stdin can take as long as the producer does, so the
			// token is checked after it, and again before each later step.
			token, err := c.freshToken(ctx)
			if err != nil {
				return err
			}
			prep, err := appapi.PrepareTerraformUpload(ctx, appURL, token, stack, size, checksum)
			if err != nil {
				return err
			}
			if err := appapi.UploadTerraformState(ctx, c.cfg.Supabase.URL, c.cfg.Supabase.AnonKey,
				prep, bytes.NewReader(data), size); err != nil {
				return err
			}
			if token, err = c.freshToken(ctx); err != nil {
				return fmt.Errorf("%w\nThe state uploaded but was not queued (upload %s) — push again", err, prep.UploadID)
			}
			done, err := appapi.CompleteTerraformUpload(ctx, appURL, token, prep.UploadID)
			if err != nil {
				return fmt.Errorf("%w\nThe state uploaded but was not queued (upload %s) — push again", err, prep.UploadID)
			}

			if !wait {
				if jsonOut {
					return printJSON(mustJSON(done))
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "Queued %s (%s, %s) as upload %s\n",
					stack, humanBytes(size), checksum[:12], done.UploadID)
				return nil
			}

			fmt.Fprintf(cmd.ErrOrStderr(), "Queued upload %s; waiting for it to be parsed...\n", done.UploadID)
			row, err := waitForTerraformUpload(ctx, c, done.UploadID, waitTimeout)
			if err != nil {
				return err
			}
			if jsonOut {
				if err := printJSON(mustJSON(row)); err != nil {
					return err
				}
			} else {
				printTerraformResult(cmd, row)
			}
			if s, _ := row["status"].(string); s != "completed" {
				return fmt.Errorf("upload %s ended %s", done.UploadID, s)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "Stack label naming this root module's state, e.g. prod/network (required)")
	cmd.Flags().StringVar(&file, "file", "", "State file to upload, or - to read stdin (required)")
	cmd.Flags().StringVar(&server, "server", "", "episki app URL (default: app_url from config or EPISKI_APP_URL)")
	cmd.Flags().BoolVar(&wait, "wait", false, "Wait for the upload to be parsed and report what changed")
	cmd.Flags().DurationVar(&waitTimeout, "wait-timeout", 5*time.Minute, "How long --wait waits")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Emit the result as JSON")
	_ = cmd.MarkFlagRequired("stack")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

// readStateFile reads a state from a path or stdin ("-"), refusing anything
// over the bucket limit before a byte is uploaded. The whole file is held in
// memory: the checksum has to be known before prepare, and stdin can only be
// read once.
func readStateFile(path string, stdin io.Reader) ([]byte, error) {
	var r io.Reader
	name := path
	if path == "-" {
		r, name = stdin, "stdin"
	} else {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%s is a directory — pass the state file", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, appapi.TerraformStateMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%s is empty", name)
	}
	if len(data) > appapi.TerraformStateMaxBytes {
		return nil, fmt.Errorf("%s is larger than the %s limit", name, humanBytes(appapi.TerraformStateMaxBytes))
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("%s is not JSON — pass terraform.tfstate or the output of `terraform show -json`", name)
	}
	return data, nil
}

func waitForTerraformUpload(ctx context.Context, c *conn, id string, timeout time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		if _, err := c.freshToken(ctx); err != nil {
			return nil, err
		}
		// The wait's context bounds each request too, so a hung request
		// can't outlast --wait-timeout or ignore Ctrl-C.
		raw, _, err := c.client.From("terraform_state_uploads").
			Select(terraformUploadSelect, "", false).
			Eq("id", id).
			Single().
			ExecuteWithContext(ctx)
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("upload %s was still being parsed after %s — check `episki terraform uploads`", id, timeout)
		}
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, notFoundErr(err, "terraform upload", id)
		}
		var row map[string]any
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, fmt.Errorf("decode upload: %w", err)
		}
		if s, _ := row["status"].(string); terraformTerminal[s] {
			return row, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("upload %s is still %v after %s — check `episki terraform uploads`", id, row["status"], timeout)
		case <-tick.C:
		}
	}
}

func printTerraformResult(cmd *cobra.Command, row map[string]any) {
	w := cmd.ErrOrStderr()
	fmt.Fprintf(w, "%s: %s\n", field(row, "stack_label"), field(row, "status"))
	if e := field(row, "error"); e != "" {
		fmt.Fprintf(w, "  error: %s\n", e)
		return
	}
	for _, k := range []struct{ label, key string }{
		{"resources", "resource_count"}, {"mapped", "mapped_count"}, {"new assets", "created_count"},
		{"removed", "removed_count"}, {"skipped", "skipped_count"}, {"without ids", "no_id_count"},
	} {
		if v := field(row, k.key); v != "" {
			fmt.Fprintf(w, "  %-12s %s\n", k.label, v)
		}
	}
}

func terraformUploadsCmd(rf *auth.RootFlags) *cobra.Command {
	var (
		lf    listFlags
		stack string
	)
	cmd := &cobra.Command{
		Use:   "uploads",
		Short: "List recent Terraform state uploads and their parse status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect(cmd.Context(), rf)
			if err != nil {
				return err
			}
			ws, err := c.requireWorkspace()
			if err != nil {
				return err
			}
			q := c.client.From("terraform_state_uploads").
				Select(terraformUploadSelect, "", false).
				Eq("workspace_id", ws)
			if stack != "" {
				q = q.Eq("stack_label", stack)
			}
			raw, _, err := q.
				Order("created_at", &postgrest.OrderOpts{Ascending: false}).
				Limit(lf.limit, "").
				Execute()
			if err != nil {
				return err
			}
			return printList(raw, []column{
				{"id", "id"}, {"stack", "stack_label"}, {"status", "status"},
				{"resources", "resource_count"}, {"mapped", "mapped_count"},
				{"new", "created_count"}, {"removed", "removed_count"}, {"created", "created_at"},
			}, lf.jsonOut)
		},
	}
	addListFlags(cmd, &lf)
	cmd.Flags().StringVar(&stack, "stack", "", "Only uploads for this stack label")
	return cmd
}
