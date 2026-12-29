package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/winstonajr/mestrion/internal/acp"
	"github.com/winstonajr/mestrion/internal/agent"
	"github.com/winstonajr/mestrion/internal/i18n"
)

const (
	// ExitSuccess indicates the command completed successfully.
	ExitSuccess = 0
	// ExitErrorGeneral indicates invalid usage or an unexpected local error.
	ExitErrorGeneral = 1
	// ExitAgentFailure indicates the ACP agent failed to start, initialize, or respond.
	ExitAgentFailure = 2
	// ExitPermissionDenied indicates a tool permission request was denied in headless mode.
	ExitPermissionDenied = 3
	// ExitTimeout indicates the prompt exceeded the configured timeout.
	ExitTimeout = 4
)

// ExitError wraps an error with a documented CLI exit code.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

type runRequest struct {
	Cwd             string
	Profile         agent.Profile
	Bin             string
	Prompt          string
	Model           string
	Mode            string
	SkipPermissions bool
	Timeout         time.Duration
}

type runEvent struct {
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	Title     string `json:"title,omitempty"`
	Status    string `json:"status,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Error     string `json:"error,omitempty"`
}

type runResult struct {
	Agent      string     `json:"agent"`
	SessionID  string     `json:"session_id"`
	Output     string     `json:"output"`
	StopReason string     `json:"stop_reason,omitempty"`
	ExitCode   int        `json:"exit_code"`
	Events     []runEvent `json:"events,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// runACPFunc executes a headless prompt against an ACP agent. Tests replace it
// to verify structured output, secret redaction, and exit codes deterministically.
var runACPFunc = executeACPRun

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9\-._~+/]+=*`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{16,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{16,}\b`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{20,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9\-]{10,}\b`),
}

func redactSecrets(text string) string {
	redacted := text
	for _, pattern := range secretPatterns {
		redacted = pattern.ReplaceAllString(redacted, "[REDACTED]")
	}
	return redacted
}

func runNonInteractive(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(commandName()+" run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		prompt       = ""
		agentID      = ""
		bin          = fs.String("bin", "", i18n.T("path to the agent binary (profile default)", "caminho do binário do agente (padrão do perfil)"))
		model        = ""
		mode         = fs.String("mode", "", i18n.T("agent mode (agent-specific)", "modo do agente (específico do agente)"))
		timeout      = fs.Duration("timeout", 2*time.Minute, i18n.T("prompt execution timeout", "tempo limite de execução do prompt"))
		jsonFlag     = fs.Bool("json", false, i18n.T("output JSON", "gera saída JSON"))
		outputFormat = fs.String("output-format", "", i18n.T("output format: text, json, or jsonl", "formato de saída: text, json ou jsonl"))
		skipPerms    = fs.Bool("dangerously-skip-permissions", false, i18n.T("auto-approve all permission requests", "aprova todas as permissões automaticamente"))
	)
	fs.StringVar(&prompt, "prompt", "", i18n.T("prompt text to send non-interactively", "texto do prompt para envio não interativo"))
	fs.StringVar(&prompt, "p", "", i18n.T("alias for --prompt", "atalho para --prompt"))
	fs.StringVar(&agentID, "agent", "", i18n.T("ACP agent ID", "ID do agente ACP"))
	fs.StringVar(&agentID, "a", "", i18n.T("alias for --agent", "atalho para --agent"))
	fs.StringVar(&model, "model", "", i18n.T("model ID (agent-specific)", "ID do modelo (específico do agente)"))
	fs.StringVar(&model, "m", "", i18n.T("alias for --model", "atalho para --model"))

	var usageErr error
	fs.Usage = func() {
		_, usageErr = fmt.Fprint(stderr, i18n.T("Usage: ", "Uso: "), commandName(), i18n.T(
			" run -p <prompt> [--json|--output-format text|json|jsonl] [--agent id] [--timeout duration] [--dangerously-skip-permissions]\n",
			" run -p <prompt> [--json|--output-format text|json|jsonl] [--agent id] [--timeout duration] [--dangerously-skip-permissions]\n",
		))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return usageErr
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf(i18n.T("unexpected run argument: %q", "argumento inesperado para run: %q"), fs.Arg(0))
	}
	format := strings.ToLower(strings.TrimSpace(*outputFormat))
	if format == "" {
		if *jsonFlag {
			format = "json"
		} else {
			format = "text"
		}
	}
	if format != "text" && format != "json" && format != "jsonl" {
		return fmt.Errorf(i18n.T("unsupported output format %q (available: text, json, jsonl)", "formato de saída %q não suportado (disponíveis: text, json, jsonl)"), format)
	}
	if *timeout <= 0 {
		return errors.New(i18n.T("--timeout must be greater than 0", "--timeout deve ser maior que 0"))
	}
	promptText := strings.TrimSpace(prompt)
	if promptText == "" && stdin != nil {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return fmt.Errorf(i18n.T("read prompt from stdin: %w", "ler prompt da entrada padrão: %w"), err)
		}
		promptText = strings.TrimSpace(string(data))
	}
	if promptText == "" {
		return errors.New(i18n.T("provide a prompt with -p/--prompt or stdin", "informe um prompt com -p/--prompt ou stdin"))
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf(i18n.T("home directory: %w", "diretório home: %w"), err)
	}
	customProfiles, err := agent.LoadCustomProfiles(home)
	if err != nil {
		return err
	}
	lastUsed := ""
	if strings.TrimSpace(agentID) == "" && strings.TrimSpace(os.Getenv("MESTRION_AGENT")) == "" {
		cfg, err := agent.LoadUserConfig(home)
		if err != nil {
			return err
		}
		lastUsed = cfg.EffectiveAgent()
	}
	profile, err := agent.ResolveWith(agentID, os.Getenv("MESTRION_AGENT"), lastUsed, customProfiles)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf(i18n.T("current directory: %w", "diretório atual: %w"), err)
	}

	runCtx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	var onEvent func(runEvent)
	if format == "jsonl" {
		enc := json.NewEncoder(stdout)
		onEvent = func(ev runEvent) {
			ev.Text = redactSecrets(ev.Text)
			ev.Title = redactSecrets(ev.Title)
			ev.Error = redactSecrets(ev.Error)
			_ = enc.Encode(ev)
		}
	}

	res, runErr := runACPFunc(runCtx, runRequest{
		Cwd:             cwd,
		Profile:         profile,
		Bin:             *bin,
		Prompt:          promptText,
		Model:           model,
		Mode:            *mode,
		SkipPermissions: *skipPerms,
		Timeout:         *timeout,
	}, onEvent)

	res.Agent = profile.ID
	res.Output = redactSecrets(res.Output)
	for i := range res.Events {
		res.Events[i].Text = redactSecrets(res.Events[i].Text)
		res.Events[i].Title = redactSecrets(res.Events[i].Title)
		res.Events[i].Error = redactSecrets(res.Events[i].Error)
	}
	exitCode := ExitSuccess
	if runErr != nil {
		var exitErr *ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.Code
		} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			exitCode = ExitTimeout
		} else {
			exitCode = ExitAgentFailure
		}
		res.Error = redactSecrets(runErr.Error())
	}
	res.ExitCode = exitCode

	switch format {
	case "json":
		if err := writeJSON(stdout, res); err != nil {
			return err
		}
	case "text":
		if res.Output != "" {
			if err := writeOutputLine(stdout, res.Output); err != nil {
				return err
			}
		}
	case "jsonl":
		enc := json.NewEncoder(stdout)
		if err := enc.Encode(runEvent{
			Type:      "result",
			SessionID: res.SessionID,
			Text:      res.Output,
			Reason:    res.StopReason,
			Error:     res.Error,
		}); err != nil {
			return err
		}
	}

	if runErr != nil {
		return &ExitError{Code: exitCode, Err: errors.New(redactSecrets(runErr.Error()))}
	}
	return nil
}

func executeACPRun(ctx context.Context, req runRequest, onEvent func(runEvent)) (res runResult, retErr error) {
	bin := req.Profile.Bin
	if req.Bin != "" {
		bin = req.Bin
	}
	client, err := acp.Start(ctx, bin, req.Profile.LaunchArgs(req.SkipPermissions), nil)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return res, &ExitError{Code: ExitTimeout, Err: err}
		}
		return res, &ExitError{Code: ExitAgentFailure, Err: err}
	}
	defer func() {
		if err := client.Close(); err != nil && retErr == nil {
			retErr = &ExitError{Code: ExitAgentFailure, Err: err}
		}
	}()

	if err := client.Initialize(ctx); err != nil {
		return res, classifyRunError(ctx, err)
	}
	session, err := client.NewSession(ctx, req.Cwd)
	if err != nil {
		return res, classifyRunError(ctx, err)
	}
	res.SessionID = session.SessionID
	if req.Model != "" {
		if err := client.SetModel(ctx, session.SessionID, req.Model); err != nil {
			return res, classifyRunError(ctx, err)
		}
	}
	if req.Mode != "" {
		if err := client.SetMode(ctx, session.SessionID, req.Mode); err != nil {
			return res, classifyRunError(ctx, err)
		}
	}

	done := make(chan acp.PromptResult, 1)
	errCh := make(chan error, 1)
	go func() {
		pr, err := client.Prompt(ctx, session.SessionID, []acp.ContentBlock{acp.TextBlock(req.Prompt)})
		if err != nil {
			errCh <- err
			return
		}
		done <- pr
	}()

	var output strings.Builder
	emit := func(ev runEvent) {
		res.Events = append(res.Events, ev)
		if onEvent != nil {
			onEvent(ev)
		}
	}
	for {
		select {
		case <-ctx.Done():
			_ = client.Cancel(session.SessionID)
			res.Output = output.String()
			return res, &ExitError{Code: ExitTimeout, Err: ctx.Err()}
		case err := <-errCh:
			res.Output = output.String()
			return res, classifyRunError(ctx, err)
		case pr := <-done:
			res.Output = output.String()
			res.StopReason = pr.StopReason
			return res, nil
		case ev, ok := <-client.Events():
			if !ok {
				res.Output = output.String()
				return res, &ExitError{Code: ExitAgentFailure, Err: errors.New("agent event stream closed")}
			}
			switch e := ev.(type) {
			case acp.UpdateEvent:
				if e.Update.Kind == "agent_message_chunk" {
					if block, ok := e.Update.Chunk(); ok && block.Text != "" {
						output.WriteString(block.Text)
						emit(runEvent{Type: "message", Text: block.Text, SessionID: e.SessionID})
					}
				} else if e.Update.Kind == "tool_call" {
					emit(runEvent{Type: "tool_call", Title: e.Update.Title, Status: e.Update.Status, SessionID: e.SessionID})
				}
			case acp.PermissionEvent:
				if req.SkipPermissions && len(e.Params.Options) > 0 {
					_ = client.SelectPermission(e.ID, e.Params.Options[0].OptionID)
					emit(runEvent{Type: "permission", Title: e.Params.ToolCall.Title, Status: "approved", SessionID: e.Params.SessionID})
					continue
				}
				_ = client.CancelPermission(e.ID)
				emit(runEvent{Type: "permission", Title: e.Params.ToolCall.Title, Status: "denied", SessionID: e.Params.SessionID})
				res.Output = output.String()
				return res, &ExitError{Code: ExitPermissionDenied, Err: fmt.Errorf("permission denied for %q", e.Params.ToolCall.Title)}
			case acp.ExitEvent:
				res.Output = output.String()
				if e.Err != nil {
					return res, &ExitError{Code: ExitAgentFailure, Err: e.Err}
				}
				return res, nil
			}
		}
	}
}

func classifyRunError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &ExitError{Code: ExitTimeout, Err: err}
	}
	return &ExitError{Code: ExitAgentFailure, Err: err}
}
