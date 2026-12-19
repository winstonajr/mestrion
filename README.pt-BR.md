# Mestrion

[English](README.md) | Português

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![Protocol: ACP](https://img.shields.io/badge/protocol-ACP-blue?style=flat-square)](https://agentclientprotocol.com)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg?style=flat-square)](LICENSE)

Interface de terminal (TUI) para comandar os cinco agentes de código mais usados através do Agent Client Protocol (ACP) — Claude Code, OpenAI Codex, Gemini (Antigravity CLI), OpenCode e GitHub Copilot — com backup e restauração em um comando de todas as configurações, skills, MCPs e do histórico completo de sessões de cada agente para migrar entre máquinas.

## Recursos

- **Uma TUI, cinco agentes ACP nativos**: executa `claude-agent-acp`, `codex-acp`, `agy acp` (Gemini), `opencode acp` e `copilot --acp` via JSON-RPC em stdio, sem scraping de PTY nem camada de adaptadores. Escolhe automaticamente o primeiro agente instalado na ordem de preferência e normaliza modelos, modos e níveis de raciocínio entre os agentes.
- **Backup e migração portáteis**: `mestrion backup` empacota configurações, skills, MCPs e o histórico completo de sessões de todos os agentes em um único `.tar.gz`; `mestrion restore` traz tudo de volta em outra máquina. Tokens de autenticação ficam de fora por padrão, bancos SQLite são copiados com snapshot (com as credenciais do OpenCode limpas) e a restauração valida caminhos e symlinks.
- **Progresso visível do backup**: terminais interativos mostram uma barra de progresso durante backup e restauração, seguida por totais de arquivos/tamanho por agente e contagem de avisos ou conflitos.
- **Continuidade de sessões**: continua a sessão mais recente do diretório atual (`-c`), escolhe qualquer sessão interativamente (`--resume` ou `Ctrl+R`), retoma por ID (`-r`) ou inicia uma nova sessão (`Ctrl+N`); sessões novas também podem começar com modelo, modo e preset de skills definidos pelas flags.
- **Skills e presets**: seletor de skills com busca aproximada (`Ctrl+S`) e múltipla seleção, anexo inline com `/nome-da-skill` e autocompletar com `Tab`, e injeção do `SKILL.md` completo como bloco de recurso de prompt uma vez por sessão. Salve e aplique presets de skills no próprio seletor.
- **Modelos, modos e raciocínio**: seletor de modelos (`Ctrl+L`) que entende os modelos em config options do Claude, as variantes `modelo[esforço]` do Codex, o esquema de família + nível de raciocínio do Gemini, a lista plana do OpenCode e os itens duplicados do Copilot; alterne modos com `Shift+Tab` ou defina `--model` / `--mode` na inicialização.
- **Tratamento de permissões**: overlay de permissão por pedido com atalhos por opção, permitir uma vez/rejeitar e contador de pedidos na fila; `--dangerously-skip-permissions` aprova os pedidos automaticamente e aplica o modo nativo de dispensa de permissões de cada agente quando disponível.
- **Fluxo de trabalho no terminal**: interface Bubble Tea com renderização Markdown, pensamentos e saídas de ferramentas recolhíveis, rolagem por mouse/teclado, paleta de comandos com busca aproximada (`Ctrl+K`), comandos slash e atualizações de uso/status em tempo real.
- **Seguro por padrão**: os arquivos de backup usam manifesto versionado, rejeitam path traversal e symlinks que escapam do diretório home, recusam sobrescrever na restauração sem `--force` e oferecem simulação com `--dry-run`.

A interface usa inglês por padrão e também oferece português do Brasil. Escolha com `--lang en` ou `--lang pt-BR`; `MESTRION_LANG` e o locale do sistema também são detectados.

## Agentes Suportados

Ordenados do mais para o menos usado. O agente padrão é o primeiro cujo binário está no `PATH` (Claude Code → Codex → Gemini → OpenCode → GitHub Copilot).

| Ordem | `--agent` | Binário | Adaptador ACP / observações |
|---|---|---|---|
| 1 | `claude` | `claude-agent-acp` | `@agentclientprotocol/claude-agent-acp`; modelos e modos expostos como config options; aliases: `claude-code`, `claude-agent-acp` |
| 2 | `codex` | `codex-acp` | `@agentclientprotocol/codex-acp`; usa variantes `modelId[effort]`; alias: `codex-acp` |
| 3 | `gemini` | `agy acp` | Antigravity CLI (Gemini); aliases: `agy`, `antigravity` |
| 4 | `opencode` | `opencode acp` | OpenCode CLI; lista plana de modelos exposta como config options |
| 5 | `copilot` | `copilot --acp` | GitHub Copilot CLI; alias: `github-copilot` |

Agentes não instalados são sinalizados no `--help` e rejeitados com mensagem clara. Use `--bin <caminho>` para apontar outro executável.

## Início Rápido

### Pré-requisitos

- Go 1.27+ para compilar do código-fonte, ou instale o binário pronto com o instalador de um comando abaixo (Windows: `.zip` em [Releases](https://github.com/winstonajr/mestrion/releases))
- Pelo menos um agente suportado instalado e autenticado (instaladores oficiais via curl):
  - **Claude Code**: `curl -fsSL https://claude.ai/install.sh | bash`, depois autentique com `claude` (`/login`)
  - **Codex**: `curl -fsSL https://chatgpt.com/codex/install.sh | sh`, depois `codex login`
  - **Gemini (Antigravity CLI)**: `curl -fsSL https://antigravity.google/cli/install.sh | bash`, depois `agy login`
  - **OpenCode**: `curl -fsSL https://opencode.ai/v2/install | bash`, depois `opencode auth login`
  - **GitHub Copilot**: `curl -fsSL https://gh.io/copilot-install | bash`, depois `copilot login`
- Claude Code e Codex rodam pelos adaptadores ACP `claude-agent-acp` e `codex-acp`; garanta que os binários dos adaptadores estejam no `PATH` (ou use `--bin`)
- Opcional: CLI `sqlite3` para snapshots online consistentes dos bancos do OpenCode e do Codex durante o backup (sem ele, os bancos são copiados como arquivos brutos com um aviso)

### Instalação

#### Instalador de um comando (Linux, macOS e WSL)

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

O script detecta seu sistema e arquitetura, baixa a última release, confere o checksum SHA-256 e instala `mestrion` em `~/.local/bin` (ou `/usr/local/bin` quando executado como root). Se `~/.local/bin` ainda não estiver no seu `PATH`:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

Fixe uma versão específica ou escolha outro destino com flags ou variáveis de ambiente:

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh -s -- --version vX.Y.Z
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh -s -- --dir "$HOME/bin"
MESTRION_INSTALL_DIR="$HOME/bin" curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

`install.sh` e `install.ps1` são anexados em toda [Release](https://github.com/winstonajr/mestrion/releases). No Windows, execute `irm https://raw.githubusercontent.com/winstonajr/mestrion/main/install.ps1 | iex`; veja os [detalhes de gerenciadores e instaladores](docs/distribution.md).

#### Download manual

Baixe o arquivo do seu sistema/arquitetura (Linux, macOS ou Windows; `amd64` ou `arm64`) em [Releases](https://github.com/winstonajr/mestrion/releases), confira os checksums publicados e coloque `mestrion` no seu `PATH`.

### Compilando do Código-Fonte

```bash
git clone https://github.com/winstonajr/mestrion.git && cd mestrion
make build
make install    # instala em ~/.local/bin/mestrion
```

Ou instale diretamente com Go:

```bash
go install github.com/winstonajr/mestrion/cmd/mestrion@latest
```

Execute:

```bash
msn                      # alias curto para mestrion
mestrion                 # nova sessão com o primeiro agente instalado na ordem de preferência
msn cx -c                # continua a última sessão do Codex neste diretório
```

`make install` instala `mestrion` e `msn`. O instalador não cria o symlink `msn` se já houver um comando com esse nome no `PATH`. `msn` foi escolhido no lugar de `mst` (usado pelo Mellanox Software Tools) e `mtn` (usado pelo SCM Monotone).

## Uso

```bash
mestrion                                    # agente padrão no diretório atual
mestrion --agent claude                     # escolhe o agente
mestrion --agent codex -c                   # continua a sessão mais recente do Codex neste diretório
mestrion --agent gemini --mode plan         # modo específico do agente
mestrion --resume                           # escolhe uma sessão interativamente
mestrion -r <id-da-sessao>                  # retoma uma sessão pelo ID
mestrion --agent opencode \
  --model opencode/deepseek-v4.1-flash-free \
  --mode build                              # modelo e modo são específicos do agente
mestrion --preset backend                   # anexa um preset de skills à primeira mensagem
mestrion --dangerously-skip-permissions      # aprova pedidos de permissão automaticamente
mestrion --list-skills                      # lista as skills encontradas e sai
mestrion doctor --json                      # verifica agentes e prontidão para backup
mestrion --version
mestrion --lang pt-BR
mestrion cc               # abre o Claude Code
mestrion bk               # alias de backup
mestrion rs backup.tar.gz # alias de restore
mestrion completion bash # gera o completion do shell
mestrion update # verifica a release e mostra instruções com checksum
```

Atalhos de agentes: `cc` (Claude), `cx` (Codex), `gm` (Gemini), `oc` (OpenCode) e `cp` (Copilot). Instale o completion gerado com `eval "$(mestrion completion bash)"` em `~/.bashrc`, `eval "$(mestrion completion zsh)"` em `~/.zshrc`, ou salve `mestrion completion fish` em `~/.config/fish/completions/mestrion.fish`. No PowerShell: `mestrion completion powershell | Out-String | Invoke-Expression`.

`mestrion update` acessa o GitHub somente quando solicitado. O comando não instala automaticamente; use as instruções exibidas para atualizar.

### Opções da CLI

| Opção | Descrição |
|---|---|
| `--agent <id>` | Perfil do agente: `claude` (`claude-code`, `claude-agent-acp`), `codex` (`codex-acp`), `gemini` (`agy`, `antigravity`), `opencode` ou `copilot` (`github-copilot`). Padrão: primeiro agente instalado na ordem de preferência |
| `-a <id>` | Forma curta de `--agent` |
| `--bin <caminho>` | Sobrescreve o caminho do binário do agente |
| `-c` | Continua a sessão mais recente do diretório atual |
| `--resume` | Escolhe uma sessão para retomar em um seletor interativo |
| `-r <id>` | Retoma uma sessão pelo ID |
| `--model <id>` | ID do modelo para a sessão (específico do agente) |
| `-m <id>` | Forma curta de `--model` |
| `--mode <id>` | ID do modo para a sessão (específico do agente) |
| `--preset <nome>` | Anexa um preset de skills à primeira mensagem |
| `-p <nome>` | Forma curta de `--preset` |
| `--dangerously-skip-permissions` | Aprova pedidos de permissão automaticamente e ativa o modo nativo de dispensa onde houver suporte |
| `--list-skills` | Lista as skills encontradas e sai |
| `--version` | Mostra a versão e sai |
| `--lang <locale>` | Define o idioma da interface: `en` ou `pt-BR` |
| `-h`, `--help` | Mostra o uso e os agentes disponíveis |

Ordem de seleção do agente: `--agent` / `-a`, `MESTRION_AGENT`, o último agente usado com sucesso em `~/.config/mestrion/config.json` e, por fim, o primeiro agente instalado na ordem de preferência. O arquivo de configuração é gravado com permissão `0600`.

### Doctor

`mestrion doctor` informa binários de agentes instalados, a versão retornada, presença de arquivos de credenciais (sem lê-los ou exibi-los), estimativa de bytes do backup, disponibilidade do SQLite e avisos. A presença do arquivo não confirma que o agente esteja autenticado. Use `mestrion doctor --json` para saída legível por máquina.

## Backup e Restauração

O diferencial do Mestrion é levar todos os seus agentes para um PC novo sem perder nenhum histórico de sessão:

```bash
mestrion backup                               # todos os agentes -> mestrion-backup-AAAAMMDD-HHMMSS.tar.gz
mestrion backup -o pc-antigo.tar.gz           # escolhe o arquivo de saída
mestrion backup -agents claude,codex          # subconjunto de agentes (ou "all")
mestrion backup --include-auth                # inclui tokens de login (excluídos por padrão)
mestrion backup --encrypt                     # criptografa com senha (solicitada sem eco)
mestrion backup --recipient age1...            # criptografa para uma chave pública age
mestrion backup --list pc-antigo.tar.gz       # inspeciona sem extrair
mestrion restore pc-antigo.tar.gz             # restaura na home atual
mestrion restore pc-antigo.tar.gz.age         # solicita a senha age
mestrion restore --identity chave.txt pc-antigo.tar.gz.age # descriptografa com arquivo de identidade age
mestrion restore --dest /mnt/pc2 --dry-run backup.tar.gz   # simula sem gravar
mestrion restore --dest /alvo --force backup.tar.gz        # sobrescreve arquivos existentes
```

`--encrypt` usa uma senha age scrypt, solicitada duas vezes sem eco; `--recipient` criptografa para um destinatário público age e implica `--encrypt`. A restauração detecta arquivos criptografados automaticamente e solicita a senha, ou aceita um arquivo de identidade age com `--identity`. Proteja senhas e arquivos de identidade separadamente do backup. Recomenda-se combinar `--include-auth` com criptografia; o comando avisa quando dados de autenticação são incluídos.

Opções do backup: `-o <arquivo>` (arquivo de saída), `-agents <lista>` (separada por vírgula, padrão todos), `--include-auth`, `--encrypt`, `--recipient <age1...>`, `--force` (sobrescreve o arquivo de saída) e `--list <arquivo>` (inspeciona sem extrair).

Opções da restauração: `--dest <dir>` (destino, padrão home do usuário), `--identity <arquivo>` (identidade age para backups criptografados para destinatário), `--force` (sobrescreve caminhos existentes), `--dry-run` (só informa contagens e tamanhos).

O que entra no arquivo (caminhos relativos ao diretório home):

| Agente | Arquivado | Excluído / condicional |
|---|---|---|
| **Claude Code** | `~/.claude` (settings, skills, agents/commands, plugins, projects e transcrições de sessão, histórico) e `~/.claude.json` (config global, servidores MCP, estado de projetos) | Logs de debug, caches, downloads, backups, shell snapshots e session env ignorados; `.credentials.json` só com `--include-auth` (credenciais no Keychain do macOS não são arquivadas) |
| **Codex** | `~/.codex` (`config.toml`, skills, sessions, índice de sessões, memórias, regras, estado/histórico SQLite, plugins) | Cache, logs, diretórios temporários, locks/sockets e `vendor_imports`; `auth.json` só com `--include-auth` |
| **Gemini** | `~/.gemini/config`, `~/.gemini/antigravity-cli` (exceto `bin`, `log`, `cache`), `~/.gemini/antigravity-acp`, `~/.gemini/settings.json`, `projects.json`, `history` | `oauth_creds.json`, `google_accounts.json`, `acp_token.json` só com `--include-auth` |
| **OpenCode** | `~/.config/opencode`, `~/.local/share/opencode` (incluindo `opencode.db` e `tool-output`) | Logs, `shell`, `snapshot`, `repos`; `auth.json` só com `--include-auth` |
| **Copilot** | `~/.copilot` (configuração, MCP, históricos em `session-state`, skills) | Logs e arquivos de lock |
| **Compartilhado** | `~/.agents/skills` e symlinks relativos dentro das árvores arquivadas (por exemplo `~/.copilot/skills/*` → `~/.gemini/config/skills/*`) | Symlinks apontando para fora da home são ignorados com aviso |

Observações:

- Os arquivos são tar comprimidos com gzip e trazem um manifesto `mestrion-backup/v1` (`mestrion-backup.json`).
- O `opencode.db` e os bancos `.sqlite` do Codex são copiados com o `.backup` online do SQLite; no OpenCode sem autenticação, as tabelas `credential`, `account` e `env_secret` são limpas e o banco passa por `VACUUM` antes de entrar no arquivo. Se o `sqlite3` não existir ou falhar, o arquivo bruto é copiado com aviso.
- Sem `--include-auth`, nenhum token viaja no arquivo: faça login de novo na máquina nova ou use `--include-auth` (o arquivo é criado com permissão `0600`).
- Rode `mestrion restore` no destino antes de abrir os agentes. Os históricos de sessão do Claude e do Codex, assim como artefatos de `brain/` e bancos de conversas do Gemini, podem deixar backups completos grandes (centenas de MB comprimidos com uso intenso).
- A restauração recusa conflitos sem `--force` e rejeita caminhos maliciosos ou symlinks que escapem da home de destino.

## Skills

O Mestrion descobre skills nos locais próprios de cada agente, com o workspace tendo prioridade sobre as raízes globais (a primeira raiz que define um nome vence). Os arquivos `SKILL.md` são lidos de `<raiz>/<nome-da-skill>/SKILL.md`; diretórios de skill que são symlinks são suportados.

| Agente | Raízes do workspace (diretório atual até a raiz do repo) | Raízes globais |
|---|---|---|
| **Claude Code** | `.claude/skills` | `~/.claude/skills` |
| **Codex** | `.agents/skills` | `~/.agents/skills`, `~/.codex/skills` |
| **Gemini** | `.agents/skills`, `.agent/skills`, `_agents/skills`, `_agent/skills` | `~/.gemini/config/skills`, `~/.gemini/antigravity-cli/skills`, `~/.gemini/antigravity-cli/builtin/skills` |
| **OpenCode** | `.opencode/skills`, `.claude/skills`, `.agents/skills` | `~/.config/opencode/skills`, `~/.claude/skills`, `~/.agents/skills` |
| **Copilot** | `.github/skills`, `.agents/skills`, `.claude/skills` | `~/.copilot/skills`, `~/.agents/skills` |

- `Ctrl+S` abre o seletor de skills: busca aproximada, `Espaço` alterna a marcação, `Enter` confirma.
- `Ctrl+A` no seletor salva a seleção atual como preset; `Tab` troca para a aba de presets, onde `Enter` aplica e `Ctrl+X` apaga um preset.
- Digitar `/nome-da-skill` na mensagem anexa a skill inline; `Tab` completa.
- Cada skill vai embutida como recurso com o `SKILL.md` completo, uma vez por sessão.
- Os presets ficam em `~/.config/mestrion/presets.json`.

## Atalhos de Teclado

- `Enter` / `Alt+Enter` : envia a mensagem / insere nova linha.
- `Esc` : fecha um overlay, limpa sugestões ou cancela o turno em andamento.
- `Ctrl+R` : abre o seletor de sessões (`Enter` retoma, setas navegam).
- `Ctrl+N` : inicia uma nova sessão.
- `Ctrl+K` : abre a paleta de comandos (comandos locais e do agente).
- `Ctrl+L` (ou `/modelo`) : abre o seletor de modelos (`↑`/`↓` escolhe o modelo, `←`/`→` ajusta o nível de raciocínio quando o agente expõe níveis, `Enter` aplica).
- `Ctrl+S` : abre o seletor de skills (`Espaço` marca, `Enter` confirma, `Tab` troca de aba, `Ctrl+A` salva preset, `Ctrl+X` apaga preset).
- `Shift+Tab` : alterna os modos do agente (ex.: Claude `default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions`; Codex `read-only`, `workspace-write`, `agent`, `agent-full-access`; Gemini `default`, `accept-edits`, `auto`, `plan`; Copilot `Agent`, `Plan`, `Autopilot`; OpenCode `build`, `plan`).
- `Ctrl+T` : mostra ou oculta os blocos de pensamento.
- `Ctrl+O` : mostra ou oculta as saídas das ferramentas.
- `PgUp` / `PgDn` ou roda do mouse : rola o transcrito.
- `Ctrl+C` : limpa a entrada, cancela o turno ou sai no segundo toque.
- `Ctrl+D` : sai.
- Pedido de permissão: `Y` ou `Enter` permite uma vez, `N` rejeita, `1`–`9` escolhe uma opção, `Esc` cancela; pedidos na fila mostram `+N`.

## Desenvolvimento e Testes

```bash
go test -v -race ./...
go vet ./...
```

Targets do Makefile:

```bash
make build         # compila bin/mestrion com versão, commit e data via ldflags
make install       # instala em ~/.local/bin/mestrion
make test          # testes unitários
make test-race     # testes com detector de data races
make coverage      # relatório de cobertura (coverage.out + coverage.html)
make check         # checagem de gofmt + go vet + testes
make lint          # check + golangci-lint se disponível
make fmt / tidy    # formatação e manutenção do go.mod
```

### CI e Releases

- **CI** verifica formatação, `go vet`, organização do módulo e testes com race detector em pushes para `main`, `develop` e branches de trabalho, além de pull requests.
- **Release** roda a cada push em `main` (e pode ser disparado manualmente): verifica o código, calcula a próxima tag SemVer a partir dos Conventional Commits desde a última tag `vX.Y.Z` (`fix`/`perf` → patch, `feat` → minor, `!` ou `BREAKING CHANGE:` → major; outros tipos ou mudanças só de docs não criam tag), compila binários para Linux, macOS e Windows em `amd64` e `arm64` e publica a tag, os arquivos e os checksums `sha256sum` no GitHub Releases.

## Contribuição

Este projeto segue **GitFlow** e [Conventional Commits](https://www.conventionalcommits.org/):

- Branches principais: `main` (releases) e `develop` (integração).
- Branches de trabalho: `feature/*`, `fix/*`, `docs/*`, `ci/*`, `chore/*`.
- Formato do commit: `<type>(scope): descrição curta no imperativo` (ex.: `feat(backup): add gzip archive restore`, `fix(tui): handle flat model lists`). Mudanças incompatíveis usam `!` ou um rodapé `BREAKING CHANGE:`; as tags de release são derivadas desses tipos de commit.

## Licença

Distribuído sob a licença **MIT**. Veja [LICENSE](LICENSE) para mais informações.
