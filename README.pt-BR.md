# Mestrion

[English](README.md) | [Português](README.pt-BR.md)

[![Versão Go](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![Protocolo: ACP](https://img.shields.io/badge/protocol-ACP-blue?style=flat-square)](https://agentclientprotocol.com)
[![CI](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml/badge.svg)](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml)
[![Verificações de cobertura](https://img.shields.io/github/actions/workflow/status/winstonajr/mestrion/ci.yml?branch=develop&label=coverage%20checks)](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/winstonajr/mestrion)](https://github.com/winstonajr/mestrion/releases)
[![Downloads](https://img.shields.io/github/downloads/winstonajr/mestrion/total)](https://github.com/winstonajr/mestrion/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/winstonajr/mestrion)](https://goreportcard.com/report/github.com/winstonajr/mestrion)
[![Licença: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

**Migre seus agentes de programação com IA para outra máquina usando um comando.**

## Por que o Mestrion existe?

Trocar de computador pode significar perder o histórico de sessões, skills, configurações e conexões MCP do Claude Code, Codex, Gemini, OpenCode, Copilot, Cursor e Cline.
Copiar os dados de cada agente manualmente é fácil de fazer errado e pode levar credenciais que você não queria migrar.
O Mestrion reúne os dados suportados em um arquivo versionado, exclui autenticação por padrão e valida caminhos na restauração.

## Início rápido

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
msn bk
msn rs mestrion-backup-AAAAMMDD-HHMMSS.tar.gz
```

Os comandos curtos são aliases: `msn bk` equivale a `mestrion backup` e `msn rs` a `mestrion restore`. O instalador verifica o SHA-256 e não cria o symlink `msn` se esse comando já existir no `PATH`. Para migrar para outra máquina em um comando, execute `mestrion migrate usuário@host`; ele verifica o destino remoto com uma simulação, pede confirmação e restaura por SSH. Também é possível transmitir diretamente com `mestrion backup -o - | mestrion restore -`.

## Configuração

O Mestrion controla os agentes pelos adaptadores ACP. Instale os requisitos dos agentes que você usa:

- **Claude Code**: `npm install -g @agentclientprotocol/claude-agent-acp`, depois `claude-agent-acp --cli auth login`
- **Codex**: `npm install -g @agentclientprotocol/codex-acp`, depois `codex login`
- **Gemini (Antigravity CLI)**: `curl -fsSL https://antigravity.google/cli/install.sh | bash`, depois `agy login`
- **OpenCode**: `curl -fsSL https://opencode.ai/v2/install | bash`, depois `opencode auth login`
- **GitHub Copilot**: `curl -fsSL https://gh.io/copilot-install | bash`, depois `copilot login`
- **Cursor**: `curl https://cursor.com/install -fsS | bash`, depois `agent login`
- **Cline**: `npm install -g cline`, depois `cline auth`

Execute `mestrion doctor` para ver quais adaptadores estão instalados e o que falta. `mestrion setup` (ou `mestrion doctor --fix`) oferece executar os comandos de instalação que faltam após confirmação; use `--yes` para confirmar sem perguntar. Opcional: instale o CLI `sqlite3` para snapshots online consistentes dos bancos do OpenCode e do Codex durante o backup.

Guias por agente explicam caminhos arquivados, autenticação e limitações conhecidas: [Claude Code](docs/agents/claude.md), [Codex](docs/agents/codex.md), [Gemini/Antigravity](docs/agents/gemini.md), [OpenCode](docs/agents/opencode.md), [GitHub Copilot](docs/agents/copilot.md), [Cursor](docs/agents/cursor.md) e [Cline](docs/agents/cline.md). Consulte [solução de problemas](docs/troubleshooting.pt-BR.md) para falhas de inicialização, restauração e atualização; veja também o [guia em inglês](docs/troubleshooting.md).

Restaure somente alguns agentes com `mestrion restore --agents claude,codex <arquivo>`; as skills compartilhadas são incluídas automaticamente. Sem `--agents`, a restauração continua incluindo todo o conteúdo do arquivo. Execute `mestrion verify <arquivo>` para validar estrutura, totais do manifesto e hashes SHA-256 por arquivo sem extrair.

Para adicionar outro agente compatível com ACP, defina um perfil em `~/.config/mestrion/agents.yaml`. Consulte o [guia de agentes personalizados](docs/custom-agents.pt-BR.md).
![Demo automática de backup e restauração](docs/media/demo-backup.gif)

## O que o Mestrion faz

- **Backup e restauração portáteis:** arquiva configurações, skills, MCPs e histórico de sessões dos agentes suportados.
- **Migração mais segura:** exclui credenciais por padrão, cria snapshots dos bancos SQLite suportados, remove credenciais das tabelas do OpenCode, valida caminhos e symlinks e não sobrescreve sem `--force` ou `--merge`; `--backup-existing` preserva arquivos substituídos em um diretório de backup com data e hora.
- **Busca e exportação de sessões:** `mestrion sessions list`, `search` e `export` leem transcrições do Claude Code e do Codex localmente ou de um arquivo de backup sem modificá-las; veja [sessões](docs/sessions.md).
- **Uma interface para sete agentes ACP:** Claude Code, Codex, Gemini/Antigravity, OpenCode, GitHub Copilot, Cursor e Cline.
- **Skills e presets:** descobre os diretórios de skills dos agentes e reutiliza seleções com presets.

### Por que não usar apenas tar, rsync ou dotfiles?

Essas ferramentas são úteis e flexíveis. A diferença do Mestrion é aplicar regras específicas dos agentes sem exigir que você mantenha suas próprias regras de cópia.

| Aspecto | Mestrion | Tar/rsync/dotfiles manual |
|---|---|---|
| Bancos SQLite de sessões | Usa snapshot online do SQLite quando `sqlite3` está disponível | Exige uma regra customizada para cópia consistente durante uso |
| Credenciais | Excluídas por padrão; segredos do banco OpenCode são removidos | Depende dos arquivos e exclusões configurados |
| Symlinks | Verifica os destinos arquivados e rejeita caminhos inseguros no restore | A segurança depende das opções e regras escolhidas |
| Conteúdo do arquivo | Manifesto versionado lista agentes, arquivos e bytes | Não há manifesto comum sem configuração própria |
| Seleção de dados por agente | Regras específicas de inclusão e exclusão | Precisa ser mantida manualmente |

### Interface de terminal

A TUI Bubble Tea oferece uma sessão ACP compartilhada, seleção de modelo e modo, skills, paleta de comandos, retomada de sessão, permissões e status de uso. Troque de agente durante a execução com `Ctrl+G` ou `/agent`; o agente ativo, modelo e modo permanecem visíveis. Uma nova sessão começa no agente escolhido; transferir contexto é opcional, vem desligado por padrão e mostra uma prévia antes do envio.

![Demo da interface do Mestrion em um terminal médio](docs/media/demo-tui.gif)

![Demo da interface do Mestrion em um terminal compacto](docs/media/demo-tui-compact.gif)

Fontes das demos e GIFs gerados ficam em [`docs/media/`](docs/media/).

## Guia rápido

| Tarefa | Forma curta | Forma completa |
|---|---|---|
| Backup | `msn bk` | `mestrion backup` |
| Restauração | `msn rs <arquivo>` | `mestrion restore <arquivo>` |
| Verificar arquivo | `msn verify <arquivo>` | `mestrion verify <arquivo>` |
| Listar sessões | — | `mestrion sessions list` |
| Exportar uma sessão | — | `mestrion sessions export <id>` |
| Migrar para um host | — | `mestrion migrate usuário@host` |
| Diagnóstico dos agentes | `msn doctor --acp` | `mestrion doctor --acp` |
| Claude Code | `msn cc` | `mestrion --agent claude` |
| Codex | `msn cx` | `mestrion --agent codex` |
| Gemini | `msn gm` | `mestrion --agent gemini` |
| OpenCode | `msn oc` | `mestrion --agent opencode` |
| Copilot | `msn cp` | `mestrion --agent copilot` |
| Cursor | `msn --agent cursor` | `mestrion --agent cursor` |
| Cline | `msn --agent cline` | `mestrion --agent cline` |

Atalhos principais: `Ctrl+R` retoma uma sessão, `Ctrl+N` inicia outra, `Ctrl+K` abre a paleta, `Ctrl+G` troca o agente, `Ctrl+L` escolhe modelos, `Ctrl+S` abre skills, `Shift+Tab` alterna o modo e `Esc` cancela/fecha. Veja a [referência completa de atalhos](docs/keybindings.md).

## Idioma

O inglês é o padrão. Escolha português do Brasil com `--lang pt-BR` ou `MESTRION_LANG=pt-BR`, ou espanhol com `--lang es` ou `MESTRION_LANG=es`; o locale do sistema também é detectado. `--lang` tem prioridade.

## Instalação

O instalador de um comando funciona em Linux, macOS e WSL:

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

Ele instala `mestrion` e, se estiver disponível, o alias curto `msn` em `~/.local/bin` (ou `/usr/local/bin` como root). Veja os binários prontos em [releases](https://github.com/winstonajr/mestrion/releases). Para compilar:

```bash
git clone https://github.com/winstonajr/mestrion.git
cd mestrion
make build
make install
```

Instale com Go (requer Go 1.27+; `mestrion` fica em `GOBIN` ou `$(go env GOPATH)/bin`):

```bash
go install github.com/winstonajr/mestrion/cmd/mestrion@latest
```

O completion do shell é gerado localmente:

```bash
eval "$(mestrion completion bash)" # adicione a ~/.bashrc
eval "$(mestrion completion zsh)"  # adicione a ~/.zshrc
mestrion completion fish           # salve em ~/.config/fish/completions/mestrion.fish
mestrion completion powershell | Out-String | Invoke-Expression
```

Os scripts de completion atendem `mestrion` e `msn`. A seleção do agente segue: `--agent`/`-a`, `MESTRION_AGENT`, último agente usado com sucesso em `~/.config/mestrion/config.json` e, por fim, primeiro agente instalado na ordem de preferência. Veja [como configurar](docs/keybindings.md#shell-completion).

`mestrion doctor` informa quais agentes estão instalados, detalhes locais de prontidão e problemas na configuração de MCP (arquivos inválidos, comandos ausentes, nomes de servidores duplicados e referências a variáveis de ambiente não definidas) sem exibir segredos. A verificação de inicialização ACP é opcional: execute `mestrion doctor --acp` (ou `--acp --json`) para verificar a negociação ACP de cada agente instalado. O limite padrão é de cinco segundos, configurável até 30 segundos com `--acp-timeout`; a verificação não cria uma sessão do agente. Consulte [solução de problemas](docs/troubleshooting.pt-BR.md).

Ao iniciar, a TUI verifica o GitHub em segundo plano e baixa e instala automaticamente releases novas após conferir os checksums SHA-256. A sessão atual continua funcionando; o binário atualizado será usado na próxima inicialização. Após a substituição, o Mestrion executa `--version` como teste rápido e restaura automaticamente o binário anterior se ele falhar. Instalações via gerenciador de pacotes, código-fonte e `go install` são detectadas e ignoradas, priorizando a atualização pelo instalador correspondente. Execute `mestrion update` para instalar na hora, `mestrion update --check` para informar se há atualização disponível sem instalar ou `mestrion update --channel beta` (ou `MESTRION_UPDATE_CHANNEL=beta`) para incluir pré-releases. Defina `MESTRION_NO_UPDATE=1` para desativar as atualizações automáticas.

## Detalhes e segurança

Consulte [backup e restauração](docs/backup.md), [sessões](docs/sessions.md), [skills](docs/skills.md), [atalhos e completion](docs/keybindings.md), [solução de problemas](docs/troubleshooting.pt-BR.md) e [segurança e privacidade](docs/security.md).

Arquivos no formato `mestrion-backup/v2` incluem hashes SHA-256 por arquivo e podem ser validados com `mestrion verify`. Arquivos no formato `mestrion-backup/v1`, inclusive os criados por versões anteriores como a v0.6.1, continuam compatíveis para inspeção, verificação e restauração. O campo da versão do Mestrion no manifesto é apenas informativo; formatos incompatíveis no futuro usarão um novo identificador. Os testes de restauração e caminhos são executados no Linux, macOS e Windows; veja a [política de compatibilidade](docs/backup.md#backup-format-compatibility).

**Resumo de segurança:** o Mestrion grava os arquivos localmente com permissão `0600`; arquivos de autenticação ficam de fora, a menos que `--include-auth` seja solicitado. O Mestrion não envia arquivos de backup nem contata provedores durante backup/restore, a menos que você execute explicitamente `mestrion migrate`, que transfere um arquivo temporário por SSH para o host informado. A restauração valida caminhos e destinos de symlinks antes de gravar e desfaz extrações parciais em caso de falha. Se você optar por transferir contexto ao trocar de agente, o resumo exato exibido na prévia será enviado ao provedor do novo agente e poderá conter informações sensíveis.

## Comunidade e suporte

Use as [Discussões do GitHub](https://github.com/winstonajr/mestrion/discussions) para dúvidas de configuração, ajuda de uso e ideias, e abra [issues](https://github.com/winstonajr/mestrion/issues/new/choose) para bugs reproduzíveis e pedidos de recursos. Consulte [SUPPORT.md](SUPPORT.md) para todos os canais de suporte, [GOVERNANCE.md](GOVERNANCE.md) para papéis e decisões do projeto e [SECURITY.md](SECURITY.md) para relatar uma vulnerabilidade em privado. Comece a contribuir com uma [`good first issue`](https://github.com/winstonajr/mestrion/labels/good%20first%20issue).

## Desenvolvimento

```bash
make check
```

Contribuições seguem GitFlow e Conventional Commits; veja [CONTRIBUTING.md](CONTRIBUTING.md). Consulte a [visão geral da arquitetura](docs/architecture.md) e os [registros de decisões de arquitetura](docs/adr/README.md) para conhecer os limites dos pacotes, os fluxos de dados e as decisões de projeto. O projeto usa licença MIT; consulte [LICENSE](LICENSE).
