package audio

// Processos (para saber quem é "filho" de quem) e sessões de áudio do Windows
// (para saber quais apps estão tocando som).

import (
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"github.com/vitorbatalha/familiashare/internal/winapi"
	"golang.org/x/sys/windows"
)

var (
	clsidMMDeviceEnumerator  = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator   = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioSessionManager2 = windows.GUID{Data1: 0x77AA99A0, Data2: 0x1BD6, Data3: 0x484F, Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidIAudioSessionControl2 = windows.GUID{Data1: 0xbfb7ff88, Data2: 0x7239, Data3: 0x4fc9, Data4: [8]byte{0x8f, 0xa2, 0x07, 0xc9, 0x50, 0xbe, 0x9c, 0x6d}}
)

type procInfo struct {
	name    string // executável em minúsculas, ex.: "discord.exe"
	parent  uint32
	created int64 // quando o processo começou (ns; 0 = não deu para saber)
}

// processes tira uma foto dos processos em execução.
func processes() map[uint32]procInfo {
	m := map[uint32]procInfo{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return m
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		m[e.ProcessID] = procInfo{strings.ToLower(windows.UTF16ToString(e.ExeFile[:])), e.ParentProcessID, created(e.ProcessID)}
	}
	return m
}

// created é quando o processo pid começou (0 se não deu para abrir o processo).
func created(pid uint32) int64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return 0
	}
	return c.Nanoseconds()
}

// parentOf devolve o pai de pid, se ele ainda existe. O Windows guarda só o NÚMERO do
// processo que criou pid, e reaproveita números de processos que já fecharam: um pai
// que começou depois do filho não é o pai de verdade. Sem essa conferência, um jogo
// aberto depois do Discord podia herdar o número do Update.exe (que abre o Discord e
// fecha) e parecer "pai" do Discord, e então ficava fora da captura — o som do jogo
// sumia ao silenciar o Discord. O mesmo valia para números reaproveitados pelo FFmpeg do
// próprio app, que reinicia com frequência.
func parentOf(procs map[uint32]procInfo, pid uint32) (uint32, bool) {
	p, ok := procs[pid]
	if !ok || p.parent == 0 || p.parent == pid {
		return 0, false
	}
	pp, ok := procs[p.parent]
	if !ok || (p.created != 0 && pp.created != 0 && pp.created > p.created) {
		return 0, false
	}
	return p.parent, true
}

// ancestors devolve a cadeia de pais de pid (sem incluir pid).
func ancestors(procs map[uint32]procInfo, pid uint32) []uint32 {
	var out []uint32
	for i := 0; i < 32; i++ {
		parent, ok := parentOf(procs, pid)
		if !ok {
			break
		}
		pid = parent
		out = append(out, pid)
	}
	return out
}

// sessionPIDs lista os processos com sessão de áudio em qualquer dispositivo de saída
// ativo. Antes só o padrão era olhado: com apps excluídos, um jogo tocando em outro
// dispositivo (um fone escolhido no próprio jogo, por exemplo) ficava sem som.
// Precisa rodar numa thread com COM inicializado.
func sessionPIDs() ([]uint32, error) {
	enum, err := winapi.CoCreateInstance(&clsidMMDeviceEnumerator, &iidIMMDeviceEnumerator)
	if err != nil {
		return nil, err
	}
	defer winapi.Release(enum)
	var coll uintptr
	// EnumAudioEndpoints(eRender, DEVICE_STATE_ACTIVE)
	if r, _, _ := syscall.SyscallN(winapi.VT(enum, 3), enum, 0, 1, uintptr(unsafe.Pointer(&coll))); int32(r) < 0 {
		return nil, winapi.HRErr(r, "EnumAudioEndpoints")
	}
	defer winapi.Release(coll)
	var n uint32
	syscall.SyscallN(winapi.VT(coll, 3), coll, uintptr(unsafe.Pointer(&n)))
	seen := map[uint32]bool{}
	var pids []uint32
	var lastErr error
	for i := uint32(0); i < n; i++ {
		var dev uintptr
		if r, _, _ := syscall.SyscallN(winapi.VT(coll, 4), coll, uintptr(i), uintptr(unsafe.Pointer(&dev))); int32(r) < 0 {
			continue
		}
		ps, err := deviceSessionPIDs(dev)
		winapi.Release(dev)
		if err != nil {
			lastErr = err
			continue
		}
		for _, p := range ps {
			if !seen[p] {
				seen[p] = true
				pids = append(pids, p)
			}
		}
	}
	if len(pids) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return pids, nil
}

// deviceSessionPIDs lista os processos com sessão de áudio num dispositivo.
func deviceSessionPIDs(dev uintptr) ([]uint32, error) {
	var mgr, senum uintptr
	if r, _, _ := syscall.SyscallN(winapi.VT(dev, 3), dev, uintptr(unsafe.Pointer(&iidIAudioSessionManager2)), 0x17, 0, uintptr(unsafe.Pointer(&mgr))); int32(r) < 0 {
		return nil, winapi.HRErr(r, "Activate SessionManager2")
	}
	defer winapi.Release(mgr)
	if r, _, _ := syscall.SyscallN(winapi.VT(mgr, 5), mgr, uintptr(unsafe.Pointer(&senum))); int32(r) < 0 {
		return nil, winapi.HRErr(r, "GetSessionEnumerator")
	}
	defer winapi.Release(senum)
	var count int32
	syscall.SyscallN(winapi.VT(senum, 3), senum, uintptr(unsafe.Pointer(&count)))
	var pids []uint32
	for i := int32(0); i < count; i++ {
		var ctl, ctl2 uintptr
		if r, _, _ := syscall.SyscallN(winapi.VT(senum, 4), senum, uintptr(i), uintptr(unsafe.Pointer(&ctl))); int32(r) < 0 {
			continue
		}
		if r, _, _ := syscall.SyscallN(winapi.VT(ctl, 0), ctl, uintptr(unsafe.Pointer(&iidIAudioSessionControl2)), uintptr(unsafe.Pointer(&ctl2))); int32(r) >= 0 {
			var state int32
			var pid uint32
			syscall.SyscallN(winapi.VT(ctl2, 3), ctl2, uintptr(unsafe.Pointer(&state)))
			syscall.SyscallN(winapi.VT(ctl2, 14), ctl2, uintptr(unsafe.Pointer(&pid)))
			if state != 2 && pid != 0 { // ignora sessões expiradas e "sons do sistema"
				pids = append(pids, pid)
			}
			winapi.Release(ctl2)
		}
		winapi.Release(ctl)
	}
	return pids, nil
}

// AppNames lista os executáveis que têm sessão de áudio agora (para a interface
// sugerir o que excluir).
func AppNames() []string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	winapi.COMInit()
	pids, _ := sessionPIDs()
	procs := processes()
	self := uint32(os.Getpid())
	seen := map[string]bool{}
	var names []string
	for _, pid := range pids {
		p, ok := procs[pid]
		if !ok || pid == self || seen[p.name] {
			continue
		}
		seen[p.name] = true
		names = append(names, p.name)
	}
	sort.Strings(names)
	return names
}
