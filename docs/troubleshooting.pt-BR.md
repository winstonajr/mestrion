# Solução de problemas

## Verificar a inicialização ACP do agente

`mestrion doctor` informa os binários instalados, versões, arquivos de credenciais detectados e tamanhos estimados de backup. Para também verificar se os agentes instalados iniciam o protocolo ACP, execute:

```sh
mestrion doctor --acp
```

Adicione `--json` para receber o resultado `acp_initialization.status` de cada agente. Os status possíveis são `initialized`, `failed`, `timeout` e `not_installed`. O limite padrão é de cinco segundos por agente; use `--acp-timeout 10s` para alterá-lo (máximo de 30 segundos).

Essa verificação é opcional. Ela inicia o agente no modo ACP e envia apenas a solicitação de protocolo `initialize`; não cria uma sessão ACP nem grava a configuração do Mestrion. O resultado `failed` pode indicar que o processo do agente encerrou ou rejeitou a solicitação de inicialização. `timeout` indica que a inicialização não terminou dentro do limite configurado.

Se a inicialização falhar, confirme se o adaptador ACP do agente está instalado e atualizado; se necessário, execute o comando normal de login do agente. A verificação do doctor não valida o acesso à conta nem envia uma solicitação ao agente.
