package metrics

import "runtime"

type RuntimeStats struct {
	Goroutines  int
	HeapAlloc   uint64
	HeapInuse   uint64
	HeapObjects uint64
	TotalAlloc  uint64
	NumGC       uint32
}

func CollectRuntimeStats() RuntimeStats {

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	return RuntimeStats{
		Goroutines:  runtime.NumGoroutine(), // Current number of goroutines
		HeapAlloc:   mem.HeapAlloc,          // Bytes currently allocated on heap
		HeapInuse:   mem.HeapInuse,          // Bytes in heap spans containing objects
		HeapObjects: mem.HeapObjects,        // Number of allocated heap objects
		TotalAlloc:  mem.TotalAlloc,         // Cumulative allocated bytes
		NumGC:       mem.NumGC,              // Number of completed GC cycles
	}
}
