//go:build windows

// process_windows.go - camada 4 no Windows: encerrar apps bloqueados.
//
// THIS IS THE MOST DANGEROUS PART OF THE PORT. On Linux, killing PID 1 by
// pior cenario. No Windows, encerrar um processo critico (csrss.exe, wininit.exe,
// lsass.exe, winlogon.exe...) causa BUGCHECK - a maquina reinicia na hora. Por
// Hence there are three independent guards before any TerminateProcess call:
//
//  1. PID guard: nunca pid <= 4 (Idle, System, smss).
//  2. Self guard: nunca o nosso proprio processo.
//  3. Deny-list: nomes de processos criticos do Windows sao recusados, mesmo
//     que o usuario os coloque num bloco.
//
// COMO ENCONTRAMOS E MATAMOS:
// O Windows nao tem /proc. Usamos CreateToolhelp32Snapshot, que devolve a lista
// de processos com PID e nome da imagem (ex: "discord.exe"), e depois
// OpenProcess + TerminateProcess.
//
// DIFFERENCE FROM LINUX: there is no cheap equivalent of /proc/<pid>/cmdline
// (a linha de comando completa exigiria ler o PEB do processo ou consultar WMI,
// both expensive and fragile). So matching is done ONLY by image name -
// imagem - que e o que o Gerenciador de Tarefas e o `tasklist` mostram, e cobre
// os casos reais.
package blocker

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processosCriticos can NOT be terminated, even if the user tries.
//
// A lista e comparada com o nome da imagem SEM a extensao ".exe" e em minusculas.
// Travar a maquina por causa de um "block add-app lsass" seria inaceitavel.
var processosCriticos = map[string]bool{
	"system":                  true,
	"registry":                true,
	"smss":                    true,
	"csrss":                   true,
	"wininit":                 true,
	"winlogon":                true,
	"services":                true,
	"lsass":                   true,
	"lsm":                     true,
	"svchost":                 true,
	"dwm":                     true,
	"sihost":                  true,
	"fontdrvhost":             true,
	"ctfmon":                  true,
	"conhost":                 true,
	"audiodg":                 true,
	"spoolsv":                 true,
	"taskhostw":               true,
	"explorer":                true,
	"msmpeng":                 true,
	"nissrv":                  true,
	"securityhealthservice":   true,
	"wudfhost":                true,
	"smartscreen":             true,
	"logonui":                 true,
}

// KillBlocked encerra os processos cujo nome de imagem bate com a lista.
//
// Retorna quantos processos foram efetivamente mortos.
func KillBlocked(processNames []string) (int, error) {
	if len(processNames) == 0 {
		return 0, nil
	}

	// Normaliza a lista do usuario uma unica vez. Aceitamos "discord" e
	// "discord.exe" - o banco guarda o nome curto, e e isso que documentamos.
	alvos := make(map[string]bool, len(processNames))
	for _, nome := range processNames {
		nome = normalizarNomeProcesso(nome)
		if nome == "" {
			continue
		}
		alvos[nome] = true
	}

	if len(alvos) == 0 {
		return 0, nil
	}

	pids, err := listarProcessos()
	if err != nil {
		return 0, fmt.Errorf("failed to enumerate processes: %w", err)
	}

	selfPID := uint32(os.Getpid())

	killed := 0

	for _, proc := range pids {
		// GUARDA 1: Idle (0), System (4) e smss (que nasce como filho do System)
		// nunca sao alvo.
		if proc.pid <= 4 {
			continue
		}

		// GUARDA 2: nunca matar a nos mesmos.
		if proc.pid == selfPID {
			continue
		}

		nome := normalizarNomeProcesso(proc.nome)
		if nome == "" {
			continue
		}

		// GUARDA 3: deny-list de processos criticos.
		if processosCriticos[nome] {
			continue
		}

		if !alvos[nome] {
			continue
		}

		if err := encerrarProcesso(proc.pid); err != nil {
			// Corrida normal: o processo ja morreu, ou e protegido pelo sistema.
			continue
		}
		killed++
	}

	return killed, nil
}

// processo e o minimo que precisamos de cada entrada do snapshot.
type processo struct {
	pid  uint32
	nome string
}

// listarProcessos enumera os processos via Toolhelp32Snapshot.
func listarProcessos() ([]processo, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	var processos []processo

	// Process32First preenche a primeira entrada; Process32Next avanca.
	if err := windows.Process32First(snapshot, &entry); err != nil {
		if err == windows.ERROR_NO_MORE_FILES {
			return nil, nil
		}
		return nil, err
	}

	for {
		processos = append(processos, processo{
			pid:  entry.ProcessID,
			nome: windows.UTF16ToString(entry.ExeFile[:]),
		})

		if err := windows.Process32Next(snapshot, &entry); err != nil {
			// Fim da enumeracao e o termino normal do laco.
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return nil, err
		}
	}

	return processos, nil
}

// encerrarProcesso abre o processo com permissao de termino e o mata.
func encerrarProcesso(pid uint32) error {
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)

	return windows.TerminateProcess(handle, 1)
}

// normalizarNomeProcesso deixa o nome comparavel: minusculas e sem ".exe".
//
// Usado nos dois lados da comparacao - na lista do usuario e no nome da imagem -
// entao "Discord.exe", "discord" e "DISCORD.EXE" batem entre si.
func normalizarNomeProcesso(nome string) string {
	nome = strings.TrimSpace(strings.ToLower(nome))
	nome = strings.TrimSuffix(nome, ".exe")
	return nome
}
