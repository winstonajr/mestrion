package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/winstonajr/mestrion/internal/i18n"
)

const (
	completionCommands = "backup bk restore rs verify migrate update doctor setup completion cc cx gm oc cp"
	completionAgents   = "claude codex gemini opencode copilot cc cx gm oc cp"
	completionFlags    = "--agent -a --bin -c -r --resume --model -m --mode --preset -p --lang --list-skills --dangerously-skip-permissions --version --help --fix --yes -y --check --channel --agents --include-auth --force --dest --dry-run --remote-bin"
)

func runCompletion(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New(i18n.T("usage: ", "uso: ") + commandName() + " completion bash|zsh|fish|powershell")
	}
	var script string
	switch args[0] {
	case "bash":
		script = bashCompletion()
	case "zsh":
		script = zshCompletion()
	case "fish":
		script = fishCompletion()
	case "powershell":
		script = powershellCompletion()
	default:
		return errors.New(i18n.F("unsupported shell %q (choose bash, zsh, fish or powershell)", "shell %q não suportado (escolha bash, zsh, fish ou powershell)", args[0]))
	}
	_, err := io.WriteString(out, script)
	return err
}

func bashCompletion() string {
	return `# Add to ~/.bashrc: eval "$(mestrion completion bash)"
_mestrion_complete() {
  local cur prev words
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  case "$prev" in
    --agent|-a) COMPREPLY=( $(compgen -W "` + completionAgents + `" -- "$cur") ); return ;;
  esac
  if [[ "$cur" == -* ]]; then
    COMPREPLY=( $(compgen -W "` + completionFlags + `" -- "$cur") )
  else
    COMPREPLY=( $(compgen -W "` + completionCommands + `" -- "$cur") )
  fi
}
complete -F _mestrion_complete mestrion msn
`
}

func zshCompletion() string {
	return `# Add to ~/.zshrc: eval "$(mestrion completion zsh)"
#compdef mestrion msn
_mestrion() {
  local -a choices
  if [[ "${words[CURRENT-1]}" == "--agent" || "${words[CURRENT-1]}" == "-a" ]]; then
    choices=(` + completionAgents + `)
  elif [[ "${words[CURRENT]}" == -* ]]; then
    choices=(` + completionFlags + `)
  else
    choices=(` + completionCommands + `)
  fi
  compadd -- $choices
}
compdef _mestrion mestrion msn
`
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString("# Add to ~/.config/fish/completions/mestrion.fish and msn.fish\n")
	for _, command := range strings.Fields(completionCommands) {
		fmt.Fprintf(&b, "complete -c mestrion -c msn -f -a %q\n", command)
	}
	for _, option := range strings.Fields(completionFlags) {
		if !strings.HasPrefix(option, "-") {
			continue
		}
		if strings.HasPrefix(option, "--") {
			fmt.Fprintf(&b, "complete -c mestrion -c msn -f -l %q\n", strings.TrimPrefix(option, "--"))
		} else {
			fmt.Fprintf(&b, "complete -c mestrion -c msn -f -s %q\n", strings.TrimPrefix(option, "-"))
		}
	}
	fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n '__fish_seen_argument -l agent -s a' -a '%s'\n", completionAgents)
	return b.String()
}

func powershellCompletion() string {
	return `# Add to your PowerShell profile: mestrion completion powershell | Out-String | Invoke-Expression
$mestrionCompleter = {
  param($wordToComplete, $commandAst, $cursorPosition)
  $previous = $commandAst.CommandElements[-2].Extent.Text
  if ($previous -in @('--agent', '-a')) {
    $values = '` + completionAgents + `'.Split(' ')
  } elseif ($wordToComplete.StartsWith('-')) {
    $values = '` + completionFlags + `'.Split(' ')
  } else {
    $values = '` + completionCommands + `'.Split(' ')
  }
  $values | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
    [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
  }
}
Register-ArgumentCompleter -CommandName mestrion, msn -ScriptBlock $mestrionCompleter
`
}
