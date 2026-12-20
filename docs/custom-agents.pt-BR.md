# Agentes ACP personalizados

O Mestrion pode iniciar agentes adicionais compatíveis com ACP usando perfis em `~/.config/mestrion/agents.yaml`. Os perfis personalizados são opcionais e não alteram a ordem de preferência dos agentes integrados.

```yaml
version: 1
agents:
  - id: agente-local
    name: Agente Local
    command: agente-local-acp
    args: ["--stdio"]
    workspace_skill_dirs: [".agente-local"]
    global_skill_dirs: [".config/agente-local/skills"]
    backup_paths: [".agente-local/config.json"]
    auth_paths: [".agente-local/token.json"]
```

Selecione o perfil com `mestrion --agent agente-local`, troque para ele com `/agent agente-local` ou `Ctrl+G`, e inclua o estado declarado no backup com `mestrion backup --agents agente-local`. A opção `--agents all` também inclui perfis personalizados que declaram pelo menos um caminho de backup ou autenticação. Perfis sem caminhos declarados nunca são incluídos nos backups.

Todos os caminhos são relativos ao diretório home do usuário, normalizados e não podem conter curingas. `backup_paths` são arquivados por padrão; `auth_paths` só são incluídos com `--include-auth`. Perfis personalizados não herdam caminhos de backup ou autenticação dos agentes integrados. Declare apenas arquivos que deseja migrar e use `--include-auth` com cuidado.

O Mestrion inicia `command` diretamente, sem shell, e passa cada item de `args` como um argumento separado. O comando precisa estar instalado e disponível no `PATH` (ou ser um caminho executável). Argumentos podem ficar visíveis para outros usuários locais na lista de processos. O comando `doctor` detecta o binário de um perfil personalizado, mas não instala agentes personalizados.
