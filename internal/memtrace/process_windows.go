package memtrace

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Layout of the Windows PROCESS_MEMORY_COUNTERS_EX structure.
type processCounters struct {
	size, pageFaults                     uint32
	peakWorkingSet, workingSet           uintptr
	peakPagedPool, pagedPool             uintptr
	peakNonPagedPool, nonPagedPool       uintptr
	pagefile, peakPagefile, privateUsage uintptr
}

var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func processMemory() (workingSet, private uint64) {
	var counters processCounters
	counters.size = uint32(unsafe.Sizeof(counters))
	ok, _, _ := getProcessMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	if ok == 0 {
		return 0, 0
	}
	return uint64(counters.workingSet), uint64(counters.privateUsage)
}
