Runtime is library offered by golang to collect data and perform operations in golang runtime

- runtime.GC() : 
    - GC runs a garbage collection and blocks the caller until the garbage collection is complete 
    - It may also block the entire program

- runtime.ReadMemStats(m *runtime.MemStats)
    - ReadMemStats populates m with memory allocator statistics
   
- runtime.MemStats.HeapInuse
    - HeapInuse is bytes in in-use spans.
    - In-use spans have at least one object in them. These spans can only be used for other objects of roughly the same size.

HeapInuse minus HeapAlloc estimates the amount of memory that has been dedicated to particular size classes, but is not currently being used. This is an upper bound on fragmentation, but in general this memory can be reused efficiently