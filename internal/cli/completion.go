package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/winstonajr/mestrion/internal/i18n"
)

const (
	completionCommands         = "run backup bk restore rs verify migrate sessions update doctor setup config completion cc cx gm oc cp"
	completionSessionsCommands = "list search export"
	completionAgents           = "claude codex gemini opencode copilot cc cx gm oc cp"
	completionFlags            = "--agent -a --bin -c -r --resume --model -m --mode --preset -p --lang --list-skills --dangerously-skip-permissions --version --help --fix --yes -y --check --channel"
	completionBackupFlags      = "--agents --include-auth --encrypt --recipient --force --jobs --list --json -o -h --help --lang"
	completionRestoreFlags     = "--agents --dest --identity --force --merge --backup-existing --dry-run --json -h --help --lang"
	completionMigrateFlags     = "--agents --include-auth --force --yes -y --dry-run --dest --remote-bin -h --help --lang"
	completionSessionsFlags    = "--agent -a --archive --identity --json --format -h --help --lang"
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
  local cur prev words sub ssub i j
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  sub=""
  ssub=""
  for ((i=1; i<COMP_CWORD; i++)); do
    case "${COMP_WORDS[i]}" in
      backup|bk) sub="backup"; break ;;
      restore|rs) sub="restore"; break ;;
      migrate) sub="migrate"; break ;;
      sessions)
        sub="sessions"
        for ((j=i+1; j<COMP_CWORD; j++)); do
          case "${COMP_WORDS[j]}" in
            list|search|export) ssub="${COMP_WORDS[j]}"; break ;;
          esac
        done
        break ;;
    esac
  done
  case "$prev" in
    --agent|-a|--agents) COMPREPLY=( $(compgen -W "` + completionAgents + `" -- "$cur") ); return ;;
    -o|--identity|--recipient|--archive) COMPREPLY=( $(compgen -f -- "$cur") ); return ;;
    --format) COMPREPLY=( $(compgen -W "md json" -- "$cur") ); return ;;
    --list)
      if [[ "$sub" == "backup" ]]; then
        COMPREPLY=( $(compgen -f -- "$cur") )
        return
      fi
      ;;
    --dest) COMPREPLY=( $(compgen -d -- "$cur") ); return ;;
  esac
  if [[ "$sub" == "restore" && "$cur" != -* ]]; then
    COMPREPLY=( $(compgen -f -- "$cur") )
    return
  fi
  if [[ "$cur" == -* ]]; then
    case "$sub" in
      backup) COMPREPLY=( $(compgen -W "` + completionBackupFlags + `" -- "$cur") ) ;;
      restore) COMPREPLY=( $(compgen -W "` + completionRestoreFlags + `" -- "$cur") ) ;;
      migrate) COMPREPLY=( $(compgen -W "` + completionMigrateFlags + `" -- "$cur") ) ;;
      sessions) COMPREPLY=( $(compgen -W "` + completionSessionsFlags + `" -- "$cur") ) ;;
      *) COMPREPLY=( $(compgen -W "` + completionFlags + `" -- "$cur") ) ;;
    esac
  elif [[ "$sub" == "sessions" && -z "$ssub" ]]; then
    COMPREPLY=( $(compgen -W "` + completionSessionsCommands + `" -- "$cur") )
  elif [[ -z "$sub" ]]; then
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
  local sub="" ssub="" prev="${words[CURRENT-1]}" i j cur="${words[CURRENT]}" flags
  local -a agents=(` + completionAgents + `)
  local -a commands=(` + completionCommands + `)
  local -a sessioncommands=(` + completionSessionsCommands + `)
  for ((i=2; i<CURRENT; i++)); do
    case "${words[i]}" in
      backup|bk) sub="backup"; break ;;
      restore|rs) sub="restore"; break ;;
      migrate) sub="migrate"; break ;;
      sessions)
        sub="sessions"
        for ((j=i+1; j<CURRENT; j++)); do
          case "${words[j]}" in
            list|search|export) ssub="${words[j]}"; break ;;
          esac
        done
        break ;;
    esac
  done
  case "$prev" in
    --agent|-a|--agents) compadd -- $agents; return ;;
    -o|--identity|--recipient|--archive) _files; return ;;
    --format) compadd -- md json; return ;;
    --list)
      if [[ "$sub" == "backup" ]]; then
        _files
        return
      fi
      ;;
    --dest) _directories; return ;;
  esac
  if [[ "$sub" == "restore" && "$cur" != -* ]]; then
    _files
    return
  fi
  if [[ "$cur" == -* ]]; then
    case "$sub" in
      backup) flags="` + completionBackupFlags + `" ;;
      restore) flags="` + completionRestoreFlags + `" ;;
      migrate) flags="` + completionMigrateFlags + `" ;;
      sessions) flags="` + completionSessionsFlags + `" ;;
      *) flags="` + completionFlags + `" ;;
    esac
    compadd -- ${=flags}
  elif [[ "$sub" == "sessions" && -z "$ssub" ]]; then
    compadd -- $sessioncommands
  elif [[ -z "$sub" ]]; then
    compadd -- $commands
  fi
}
compdef _mestrion mestrion msn
`
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString("# Add to ~/.config/fish/completions/mestrion.fish and msn.fish\n")
	for _, command := range strings.Fields(completionCommands) {
		fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n '__fish_use_subcommand' -a %q\n", command)
	}
	for _, option := range strings.Fields(completionFlags) {
		if !strings.HasPrefix(option, "-") {
			continue
		}
		if strings.HasPrefix(option, "--") {
			fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n 'not __fish_seen_subcommand_from backup bk restore rs migrate sessions' -l %q\n", strings.TrimPrefix(option, "--"))
		} else {
			fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n 'not __fish_seen_subcommand_from backup bk restore rs migrate sessions' -s %q\n", strings.TrimPrefix(option, "-"))
		}
	}
	fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n '__fish_seen_argument -l agent -s a' -a '%s'\n", completionAgents)

	backupCond := "'__fish_seen_subcommand_from backup bk'"
	restoreCond := "'__fish_seen_subcommand_from restore rs'"
	migrateCond := "'__fish_seen_subcommand_from migrate'"
	write := func(cond, line string) {
		fmt.Fprintf(&b, "complete -c mestrion -c msn -f -n %s %s\n", cond, line)
	}
	agentsArg := fmt.Sprintf("-r -a '%s'", completionAgents)
	for _, line := range []string{
		"-l agents " + agentsArg,
		"-l include-auth",
		"-l encrypt",
		"-l recipient -r -F",
		"-l force",
		"-l jobs -r",
		"-l list -r -F",
		"-s o -r -F",
		"-s h -l help",
	} {
		write(backupCond, line)
	}
	for _, line := range []string{
		"-l agents " + agentsArg,
		"-l dest -r -F",
		"-l identity -r -F",
		"-l force",
		"-l merge -r -a 'keep-existing keep-newer prefer-archive'",
		"-l backup-existing",
		"-l dry-run",
		"-s h -l help",
	} {
		write(restoreCond, line)
	}
	write(restoreCond, "-F")
	for _, line := range []string{
		"-l agents " + agentsArg,
		"-l include-auth",
		"-l force",
		"-s y -l yes",
		"-l dry-run",
		"-l dest -r -F",
		"-l remote-bin -r",
		"-s h -l help",
	} {
		write(migrateCond, line)
	}
	sessionsCond := "'__fish_seen_subcommand_from sessions'"
	write("'__fish_seen_subcommand_from sessions; and not __fish_seen_subcommand_from list search export'", "-a '"+completionSessionsCommands+"'")
	for _, line := range []string{
		"-l agent " + agentsArg,
		"-l archive -r -F",
		"-l identity -r -F",
		"-l json",
		"-l format -r -a 'md json'",
		"-s h -l help",
	} {
		write(sessionsCond, line)
	}
	return b.String()
}

func powershellCompletion() string {
	return `# Add to your PowerShell profile: mestrion completion powershell | Out-String | Invoke-Expression
$mestrionCompleter = {
  param($wordToComplete, $commandAst, $cursorPosition)
  $elements = $commandAst.CommandElements
  $previous = if ($elements.Count -ge 2) { $elements[$elements.Count - 2].Extent.Text } else { '' }
  $sub = ''
  for ($i = 1; $i -lt $elements.Count; $i++) {
    switch ($elements[$i].Extent.Text.Trim("'").Trim('"')) {
      { $_ -in @('backup', 'bk') } { $sub = 'backup'; break }
      { $_ -in @('restore', 'rs') } { $sub = 'restore'; break }
      'migrate' { $sub = 'migrate'; break }
      'sessions' { $sub = 'sessions'; break }
    }
    if ($sub) { break }
  }
  $values = @()
  if ($previous -in @('--agent', '-a', '--agents')) {
    $values = '` + completionAgents + `'.Split(' ')
  } elseif (($sub -eq 'backup' -and $previous -eq '--list') -or $previous -in @('-o', '--identity', '--recipient', '--archive') -or ($sub -eq 'restore' -and -not $wordToComplete.StartsWith('-'))) {
    $values = Get-ChildItem -Path "$wordToComplete*" -ErrorAction SilentlyContinue | ForEach-Object { $_.Name }
  } elseif ($previous -eq '--format') {
    $values = @('md', 'json')
  } elseif ($sub -eq 'sessions' -and $previous -eq 'sessions' -and -not $wordToComplete.StartsWith('-')) {
    $values = '` + completionSessionsCommands + `'.Split(' ')
  } elseif ($previous -eq '--dest') {
    $values = Get-ChildItem -Path "$wordToComplete*" -Directory -ErrorAction SilentlyContinue | ForEach-Object { $_.Name }
  } elseif ($wordToComplete.StartsWith('-')) {
    if ($sub -eq 'backup') {
      $values = '` + completionBackupFlags + `'.Split(' ')
    } elseif ($sub -eq 'restore') {
      $values = '` + completionRestoreFlags + `'.Split(' ')
    } elseif ($sub -eq 'migrate') {
      $values = '` + completionMigrateFlags + `'.Split(' ')
    } elseif ($sub -eq 'sessions') {
      $values = '` + completionSessionsFlags + `'.Split(' ')
    } else {
      $values = '` + completionFlags + `'.Split(' ')
    }
  } elseif (-not $sub) {
    $values = '` + completionCommands + `'.Split(' ')
  }
  $values | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
    [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
  }
}
Register-ArgumentCompleter -CommandName mestrion, msn -ScriptBlock $mestrionCompleter
`
}
