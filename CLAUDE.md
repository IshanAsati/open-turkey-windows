# Open Turkey

Bloqueador de produtividade via linha de comando (CLI) + serviço do sistema, para
**Linux** e **Windows**.

Organiza o bloqueio em **blocos** (grupos nomeados) de **sites** (domínios) e
**apps** (nomes de processos). Ao ativar um bloco, um daemon garante
continuamente que as camadas de bloqueio estejam aplicadas.

## Build

Linux:

```bash
export PATH="/usr/local/go/bin:$PATH"
make build            # CGO_ENABLED=0 go build -o open-turkey ./cmd/open-turkey
sudo ./install.sh     # compila + instala binário, wrapper, sudoers, systemd e DB
```

Windows (PowerShell como Administrador):

```powershell
powershell -ExecutionPolicy Bypass -File install.ps1
```

Build sem CGo porque o driver SQLite é `modernc.org/sqlite` (Go puro), então a
compilação cruzada funciona sem toolchain C.

Para verificar as duas plataformas:

```bash
go build ./...                      # compila o SO atual
GOOS=linux go build ./...           # compila para Linux
GOOS=linux go vet ./...
go test ./...                       # testes de lógica pura (rodam em qualquer SO)
```

## Arquitetura

- **Entrypoint** (`cmd/open-turkey/main.go`): enxuto, só delega a `cli.Execute()`.
- **CLI** (`internal/cli/`): comandos Cobra. `block.go` (CRUD de blocos),
  `control.go` (`start`/`stop`/`unlock`/`status`), `cleanup.go` (limpeza de
  emergência usada pelo desinstalador), `daemon.go` (ponte para o daemon).
- **Camadas de bloqueio** (`internal/blocker/`): arquivo de hosts, firewall,
  políticas de navegador e kill de processos. A lógica pura de domínios vive em
  `domains.go` (sem build tag); cada camada tem uma implementação por SO.
- **Daemon** (`internal/daemon/`): reaplica as camadas a cada 5s caso algo seja
  alterado manualmente. O loop é comum (`daemon.go`); a inicialização é por SO.
- **DB** (`internal/db/`): SQLite com WAL. O caminho varia por SO (`path_*.go`).
- **Lock** (`internal/lock/`): desafio de digitação que trava a desativação de um
  bloco (`--lock`), criando atrito contra desativação impulsiva. O desafio tem um
  piso (`lock.MinLockChars`): um bloqueio com desafio vazio seria destravado com
  um Enter, então valores menores são elevados ao piso tanto na ativação quanto na
  execução do desafio.
- **Invariante de trava no DB** (`internal/db/`): `AddSites`, `AddApps`,
  `RemoveSites` e `RemoveApps` recusam alterações em bloco ativo E travado,
  retornando `db.ErrBlockLocked`. O guard vive na camada de dados para que TODO
  chamador (CLI, GUI, código futuro) fique protegido — não dá para contornar a
  trava esvaziando o bloco e deixando o auto-desativar rodar.
- **Privilege** (`internal/privilege/`): verificação de root/Administrador,
  usada para falhar cedo com mensagem clara em vez de dar "Access is denied" no
  meio da operação.

### Separação por sistema operacional (build tags)

O código é dividido com `//go:build linux` / `//go:build windows`. Nenhum arquivo
sem build tag depende de APIs de plataforma.

| Camada | Linux | Windows |
|---|---|---|
| hosts | `hosts_linux.go` — `/etc/hosts`, LF, sem flush de DNS | `hosts_windows.go` — `%SystemRoot%\System32\drivers\etc\hosts`, CRLF, `ipconfig /flushdns` |
| firewall | `firewall_linux.go` — chain `OPEN-TURKEY` no iptables, IPv4 | `firewall_windows.go` — regras de saída no `netsh advfirewall`, IPv4 **e** IPv6 |
| browser | `browser_linux.go` — JSON em `/etc/...` | `browser_windows.go` — `HKLM\Software\Policies\...`, valores numerados |
| process | `process_linux.go` — `/proc` + `SIGKILL` | `process_windows.go` — Toolhelp32 + `TerminateProcess` |
| daemon | `run_linux.go` — systemd + SIGTERM | `run_windows.go` — SCM (`x/sys/windows/svc`) + Event Log, com fallback para console |
| DB path | `/var/lib/open-turkey/` | `%ProgramData%\open-turkey\` |

`hosts.go`, `daemon.go` e `domains.go` são compartilhados: contêm a lógica que não
depende do SO.

### Detalhes do Windows que exigem cuidado

- **Process kill é a parte perigosa.** Encerrar `csrss.exe`, `lsass.exe` ou
  `winlogon.exe` causa bugcheck. `process_windows.go` tem três guardas: `pid <= 4`,
  o próprio PID, e uma deny-list de nomes críticos que o usuário não consegue
  furar. `process_windows_test.go` trava essa lista no lugar.
- **O `netsh advfirewall` não tem parâmetro `group=`.** As regras são identificadas
  pelo prefixo de nome `Open-Turkey-` com hash do IP. A verificação de adulteração
  compara nomes, não rótulos — assim funciona em Windows localizado.
- **`ipconfig /flushdns` exige elevação.** Por isso é chamado só nos wrappers
  públicos (`ApplyHosts`/`RemoveHosts`) e como melhor-esforço: falhar no flush não
  desfaz o bloqueio já gravado.
- **Não dá para substituir um `.exe` em execução.** `install.ps1` para e remove o
  serviço antes de copiar — o espelho do workaround de `ETXTBSY` no Linux.
- **Correspondência de processos é só pelo nome da imagem.** Não há equivalente
  barato de `/proc/<pid>/cmdline` (exigiria ler o PEB ou consultar WMI), então
  um app lançado por um caminho alternativo pode escapar da camada 4. O nome é
  normalizado (`discord` / `Discord.exe` batem).
- **Estrutura das políticas:** políticas de lista no registry são valores
  numerados a partir de 1 numa subchave com o nome da política
  (`...\URLBlocklist\1 = "facebook.com"`). O Firefox usa
  `...\WebsiteFilter\Block\1..N`. Só apagamos as subchaves que criamos, para não
  destruir políticas alheias.

## Instalação no sistema

Linux: `make install` copia tudo para fora do diretório-fonte: binário real em
`/usr/local/bin/open-turkey-bin`, wrapper `open-turkey` (faz `exec sudo`), regra
em `/etc/sudoers.d/open-turkey`, unidade `open-turkey.service` e o DB em
`/var/lib/open-turkey/`.

Windows: `install.ps1` compila e instala em `C:\Program Files\open-turkey\`, cria
`C:\ProgramData\open-turkey\` com ACL restrita, registra o serviço `OpenTurkey`
com início automático e reinício em falha, e adiciona ao `PATH` da máquina. O
`requireAdministrator` vem do manifesto embutido (`cmd/open-turkey/winres/`),
que substitui o wrapper com sudo.

Nos dois casos, o programa instalado não depende da pasta do projeto.

## Comandos

Uso e exemplos completos no `README.md`. Resumo:
`block create|add-site|add-app|remove-site|remove-app|list|info|remove`,
`start [--lock]`, `stop`, `unlock`, `status`.

Comando oculto: `cleanup` remove todas as camadas de bloqueio do sistema sem
consultar o banco. É usado pelo desinstalador e serve para recuperar uma máquina
cujo banco foi apagado com bloqueios ainda aplicados.

`cleanup` respeita a trava (lock): se houver algum bloco ativo E travado, ele
exige o mesmo desafio de digitação do `unlock` antes de remover qualquer camada.
Com `--force` (alias `--for-uninstall`) o desafio é pulado — o flag é documentado
como EQUIVALENTE a desbloquear e existe apenas para o desinstalador não travar
esperando entrada que ninguém pode digitar. Sem bloco travado (inclusive sem
banco), `cleanup` roda direto, então desinstalação e recuperação seguem
funcionando de forma não assistida.
