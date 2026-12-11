//go:build windows

package memorymaintenance

import (
	"context"
	"errors"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const webView2Executable = "msedgewebview2.exe"

var psapi = windows.NewLazySystemDLL("psapi.dll")

var (
	getProcessMemoryInfo = psapi.NewProc("GetProcessMemoryInfo")
	emptyWorkingSet      = psapi.NewProc("EmptyWorkingSet")
)

type platformResult struct {
	supported         bool
	targetedProcesses int
	trimmedProcesses  int
	errors            int
	err               error
}

type processSnapshot struct {
	parentID uint32
	exeName  string
}

type processIdentity struct {
	pid        uint32
	handle     windows.Handle
	creationAt windows.Filetime
}

type validatedProcess struct {
	target    processIdentity
	ancestors []processIdentity
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

func trimRendererWorkingSets(ctx context.Context, threshold uint64) platformResult {
	result := platformResult{supported: true}
	if err := ctx.Err(); err != nil {
		result.err = err
		return result
	}

	processes, err := snapshotProcesses()
	if err != nil {
		result.err = ErrRendererMaintenance
		return result
	}
	rootPID := windows.GetCurrentProcessId()
	pids := descendantProcessIDs(processes, rootPID)
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			result.err = err
			return result
		}
		entry, ok := processes[pid]
		if !ok || !strings.EqualFold(entry.exeName, webView2Executable) {
			continue
		}

		trimmed, targeted, operationErr := trimProcessWorkingSet(ctx, pid, rootPID, threshold)
		if targeted {
			result.targetedProcesses++
		}
		if operationErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				result.err = ctxErr
				return result
			}
			result.errors++
			continue
		}
		if trimmed {
			result.trimmedProcesses++
		}
	}
	return result
}

func snapshotProcesses() (map[uint32]processSnapshot, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	processes := make(map[uint32]processSnapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return nil, err
	}
	for {
		processes[entry.ProcessID] = processSnapshot{
			parentID: entry.ParentProcessID,
			exeName:  windows.UTF16ToString(entry.ExeFile[:]),
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return processes, nil
			}
			return nil, err
		}
	}
}

func descendantProcessIDs(processes map[uint32]processSnapshot, root uint32) []uint32 {
	children := make(map[uint32][]uint32)
	for pid, process := range processes {
		children[process.parentID] = append(children[process.parentID], pid)
	}
	for parentID := range children {
		sort.Slice(children[parentID], func(i, j int) bool {
			return children[parentID][i] < children[parentID][j]
		})
	}

	seen := map[uint32]bool{root: true}
	queue := []uint32{root}
	var descendants []uint32
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]
		for _, pid := range children[parentID] {
			if seen[pid] {
				continue
			}
			seen[pid] = true
			descendants = append(descendants, pid)
			queue = append(queue, pid)
		}
	}
	return descendants
}

func trimProcessWorkingSet(
	ctx context.Context,
	pid uint32,
	rootPID uint32,
	threshold uint64,
) (trimmed, targeted bool, err error) {
	validated, err := openAndValidateProcess(ctx, pid, rootPID)
	if err != nil {
		return false, false, err
	}
	defer validated.close()

	workingSet, err := processWorkingSet(validated.target.handle)
	if err != nil {
		return false, false, err
	}
	if workingSet < threshold {
		return false, false, nil
	}
	if err := callEmptyWorkingSet(validated.target.handle); err != nil {
		return false, true, err
	}
	return true, true, nil
}

func openAndValidateProcess(ctx context.Context, pid, rootPID uint32) (*validatedProcess, error) {
	access := uint32(windows.PROCESS_QUERY_INFORMATION | windows.PROCESS_SET_QUOTA | windows.SYNCHRONIZE)
	handle, err := windows.OpenProcess(access, false, pid)
	if err != nil {
		return nil, err
	}
	validated := &validatedProcess{
		target: processIdentity{pid: pid, handle: handle},
	}
	if err := fillProcessCreationTime(&validated.target); err != nil {
		validated.close()
		return nil, err
	}
	if err := ensureProcessAlive(handle); err != nil {
		validated.close()
		return nil, err
	}
	if err := verifyWebView2Identity(handle); err != nil {
		validated.close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		validated.close()
		return nil, err
	}

	processes, err := snapshotProcesses()
	if err != nil {
		validated.close()
		return nil, err
	}
	entry, ok := processes[pid]
	if !ok || !strings.EqualFold(entry.exeName, webView2Executable) {
		validated.close()
		return nil, errors.New("process is no longer a WebView2 descendant")
	}
	chain, err := processAncestorChain(processes, pid, rootPID)
	if err != nil {
		validated.close()
		return nil, err
	}

	rootCreation, err := currentProcessCreationTime(rootPID)
	if err != nil {
		validated.close()
		return nil, err
	}
	child := validated.target
	for _, parentPID := range chain[1:] {
		if err := ctx.Err(); err != nil {
			validated.close()
			return nil, err
		}

		parent := processIdentity{pid: parentPID}
		if parentPID == rootPID {
			parent.creationAt = rootCreation
		} else {

			if !strings.EqualFold(processes[parentPID].exeName, webView2Executable) {
				validated.close()
				return nil, errors.New("process belongs to another application")
			}
			parent.handle, err = openAncestorProcess(parentPID)
			if err != nil {
				validated.close()
				return nil, err
			}
			if err := fillProcessCreationTime(&parent); err != nil {
				windows.CloseHandle(parent.handle)
				validated.close()
				return nil, err
			}
			if err := ensureProcessAlive(parent.handle); err != nil {
				windows.CloseHandle(parent.handle)
				validated.close()
				return nil, err
			}
			if err := verifyWebView2Identity(parent.handle); err != nil {
				windows.CloseHandle(parent.handle)
				validated.close()
				return nil, err
			}
			validated.ancestors = append(validated.ancestors, parent)
		}

		if !creationTimeAtOrAfter(child.creationAt, parent.creationAt) {
			validated.close()
			return nil, errors.New("process creation order is inconsistent")
		}
		child = parent
	}

	if err := ensureProcessAlive(validated.target.handle); err != nil {
		validated.close()
		return nil, err
	}
	for _, ancestor := range validated.ancestors {
		if err := ensureProcessAlive(ancestor.handle); err != nil {
			validated.close()
			return nil, err
		}
	}
	return validated, nil
}

func openAncestorProcess(pid uint32) (windows.Handle, error) {
	access := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
	return windows.OpenProcess(access, false, pid)
}

func currentProcessCreationTime(pid uint32) (windows.Filetime, error) {
	if pid != windows.GetCurrentProcessId() {
		return windows.Filetime{}, errors.New("process root is not current process")
	}
	identity := processIdentity{pid: pid, handle: windows.CurrentProcess()}
	if err := fillProcessCreationTime(&identity); err != nil {
		return windows.Filetime{}, err
	}
	return identity.creationAt, nil
}

func fillProcessCreationTime(identity *processIdentity) error {
	var exitTime, kernelTime, userTime windows.Filetime
	return windows.GetProcessTimes(
		identity.handle,
		&identity.creationAt,
		&exitTime,
		&kernelTime,
		&userTime,
	)
}

func ensureProcessAlive(handle windows.Handle) error {
	state, err := windows.WaitForSingleObject(handle, 0)
	if err != nil || state == windows.WAIT_FAILED {
		return errors.New("process state is unavailable")
	}
	if state != uint32(windows.WAIT_TIMEOUT) {
		return errors.New("process has exited")
	}
	return nil
}

func processAncestorChain(processes map[uint32]processSnapshot, pid, rootPID uint32) ([]uint32, error) {
	chain := []uint32{pid}
	seen := map[uint32]struct{}{pid: {}}
	for pid != rootPID {
		entry, ok := processes[pid]
		if !ok || entry.parentID == 0 || entry.parentID == pid {
			return nil, errors.New("process ancestor chain is incomplete")
		}
		pid = entry.parentID
		if _, ok := seen[pid]; ok {
			return nil, errors.New("process ancestor chain contains a cycle")
		}
		seen[pid] = struct{}{}
		chain = append(chain, pid)
	}
	return chain, nil
}

func creationTimeAtOrAfter(child, parent windows.Filetime) bool {
	if child.HighDateTime != parent.HighDateTime {
		return child.HighDateTime > parent.HighDateTime
	}
	return child.LowDateTime >= parent.LowDateTime
}

func verifyWebView2Identity(handle windows.Handle) error {

	pathBuffer := make([]uint16, 32768)
	pathLength := uint32(len(pathBuffer))
	if err := windows.QueryFullProcessImageName(handle, 0, &pathBuffer[0], &pathLength); err != nil {
		return err
	}
	path := windows.UTF16ToString(pathBuffer[:pathLength])
	lastSeparator := strings.LastIndexAny(path, `\\/`)
	name := path
	if lastSeparator >= 0 {
		name = path[lastSeparator+1:]
	}
	if !strings.EqualFold(name, webView2Executable) {
		return errors.New("unexpected process identity")
	}
	return nil
}

func (p *validatedProcess) close() {
	for i := len(p.ancestors) - 1; i >= 0; i-- {
		windows.CloseHandle(p.ancestors[i].handle)
	}
	windows.CloseHandle(p.target.handle)
}

func processWorkingSet(handle windows.Handle) (uint64, error) {
	counters := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	result, _, callErr := getProcessMemoryInfo.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(unsafe.Sizeof(counters)),
	)
	if result == 0 {
		if callErr == nil {
			callErr = ErrRendererMaintenance
		}
		return 0, callErr
	}
	return uint64(counters.workingSetSize), nil
}

func callEmptyWorkingSet(handle windows.Handle) error {
	result, _, callErr := emptyWorkingSet.Call(uintptr(handle))
	if result == 0 {
		if callErr == nil {
			callErr = ErrRendererMaintenance
		}
		return callErr
	}
	return nil
}
