package main

import (
	"fmt"
	"runtime"
)

func memInuseMB() float64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.HeapInuse) / (1024 * 1024)
}

func main() {

	runtime.GC()
	beforeCreate := memInuseMB()

	const n = 200_000
	m := make(map[int][64]byte, n)

	for i := 0; i < n; i++ {
		m[i] = [64]byte{byte(i)}
	}
	runtime.GC()
	afterInsert := memInuseMB()

	for i := 0; i < n-10; i++ {
		delete(m, i)
	}
	runtime.GC()
	afterDelete := memInuseMB()

	// Reinsert keys FIRST:
	for i := 0; i < n-10; i++ {
		m[i] = [64]byte{byte(i + 1)}
	}

	runtime.GC()
	afterReuse := memInuseMB()
	runtime.KeepAlive(m)

	// NOW drop the reference and run GC:
	m = nil
	runtime.GC()
	afterDrop := memInuseMB()


	_ = m
	runtime.KeepAlive(afterReuse)

	fmt.Printf("Before create: %.2f MB\n", beforeCreate)
	fmt.Printf("After insert:  %.2f MB\n", afterInsert)
	fmt.Printf("After delete:  %.2f MB (map still holds backing memory)\n", afterDelete)
	fmt.Printf("After reuse:   %.2f MB (reuses existing slots/capacity)\n", afterReuse)
	fmt.Printf("After m = nil: %.2f MB (reclaimed after GC)\n", afterDrop)
}