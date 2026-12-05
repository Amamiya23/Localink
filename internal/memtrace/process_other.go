//go:build !windows

package memtrace

func processMemory() (workingSet, private uint64) { return 0, 0 }
