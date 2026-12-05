// Package memtrace records opt-in process and Go memory samples.
package memtrace

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync"
	"time"
)

var trace struct {
	sync.Mutex
	file  *os.File
	start time.Time
}

func Start(path string) (func(), error) {
	trace.Lock()
	if trace.file != nil {
		trace.Unlock()
		return nil, fmt.Errorf("a memory trace is already active")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		trace.Unlock()
		return nil, err
	}
	trace.file, trace.start = f, time.Now()
	trace.Unlock()

	Record("startup", 0, 0)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				Record("sample", 0, 0)
			case <-stop:
				return
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		Record("shutdown", 0, 0)
		trace.Lock()
		defer trace.Unlock()
		trace.file = nil
		if err := f.Close(); err != nil {
			log.Printf("close memory trace: %v", err)
		}
	}, nil
}

// Record writes only metrics and dimensions. It does not include image paths or names.
func Record(event string, width, height int) {
	trace.Lock()
	defer trace.Unlock()
	if trace.file == nil {
		return
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	workingSet, private := processMemory()
	row := struct {
		MS            int64  `json:"ms"`
		Event         string `json:"event"`
		Width         int    `json:"width,omitempty"`
		Height        int    `json:"height,omitempty"`
		HeapAlloc     uint64 `json:"go_heap_bytes"`
		HeapInuse     uint64 `json:"go_heap_inuse_bytes"`
		RuntimeMapped uint64 `json:"go_mapped_minus_released_bytes"`
		GCCount       uint32 `json:"gc_count"`
		WorkingSet    uint64 `json:"working_set_bytes,omitempty"`
		Private       uint64 `json:"private_commit_bytes,omitempty"`
	}{time.Since(trace.start).Milliseconds(), event, width, height, stats.HeapAlloc, stats.HeapInuse,
		stats.Sys - stats.HeapReleased, stats.NumGC, workingSet, private}
	if err := json.NewEncoder(trace.file).Encode(row); err != nil {
		log.Printf("write memory trace: %v", err)
	}
}
