package profiling

import "runtime"

type Config struct {
	BlockProfileRate     int
	MutexProfileFraction int
}

func Enable(cfg Config) {
	runtime.SetBlockProfileRate(cfg.BlockProfileRate)         // Understand where goroutines spend time waiting
	runtime.SetMutexProfileFraction(cfg.MutexProfileFraction) // Understand lock contention
}
