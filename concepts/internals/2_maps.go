package internals

import "fmt"


/* 
	A Map is hash table with buckets where each bucket holds multiple key-value pairs

	Internally go uses a structure similar to 

	type hmap struct {
       count     int           		// number of elements
       B         uint8         		// log2(number of buckets) || controls number of buckets (2^B)
       buckets   unsafe.Pointer.  	// []bucket → main storage. Bucket stores key-value pairs If full → overflow bucket is used
       oldbuckets unsafe.Pointer 	// []oldbuckets → used during resizing
       hash0     uint32             // Hash → determines bucket index generated with randomized seed during initialization
       nevacuate   int 				// how much has been moved used during resizing
    }


	- Each bucket stores:	Up to 8 key-value pairs plus overflow pointer if needed
	- If two keys go to same bucket: stored in same bucket if full → overflow bucket is created
	- the unsafe.Pointer for buckets in hmap points to a contiguous array of bucket structures, not a linked list
	- if bucket is full key hash collides then overflow bucket is created not in regular file regular will be indexed by key thats it


	Load factor controls when resizing happens :
		- entries / buckets
		- High -> triggers resize
		- Low -> Efficient

	Memory Behavior of maps :
		- Do not shrink automatically (Ends up in memory leak instead create new maps)
		- Retain memory even after deletions
		- Because they reuse it for future allocations instead of releasing it to os

	Using new or var m map[string]int : if you try to write it then it will panic while read will be ok as unsafe.Pointer value is nil

	Key rules in map: 
		Allowed: int, string, bool, arrays 

	Values rules in map : 
		Value can be anything (map, slices, interface, functions...)

	Additional notes: struct and interface allowed as keys, but value inside struct should be comparable 
	or in case of interface those contract types allowed where value is comparable

	From GO 1.24 onwards it uses swiss table implementation instead of overflow pointer implementation 

	find more details in :
		-  https://go.dev/blog/swisstable
		-  https://github.com/golang/go/blob/master/src/internal/runtime/maps/map.go

	while the behavior at application level remain unchanged only runtime implementation has been changed

*/


/* 
	Practice playground : tested that after deletion and insertion of key still uses same location
	Example : practice/maps/override_deleted_key_enteries
		Before create: 0.43 MB
		After insert:  20.45 MB
		After delete:  20.45 MB (map still holds backing memory)
		After reuse:   20.45 MB (reuses existing slots/capacity)
		After m = nil: 0.43 MB (reclaimed after GC)

	Q1 : so it claim only if the key is same which was deleted or will it be independent of that ??
*/

func MapCreation() {

	// using make
	m := make(map[string]int)

	// using literals
	n := map[string]int{
		"a": 1,
	}

	fmt.Printf("m %v & n : %v", m, n)
}

func MapOperations() {
	m := make(map[string]int)
	m["a"] = 1

	// Read operation
	val := m["a"]
	fmt.Printf("Read operation %v \n", val)

	// Safe check operation
	val, ok := m["key"]
	fmt.Printf("Safe check operation , val : %v, ok : %v \n", val, ok)

	// delete : safe operation not panic even ele not exist
	fmt.Println("Before delete where key not exist")
	delete(m, "key")
	fmt.Printf("After delete where key not exist %v \n", m)

	// delete : safe operation not panic even ele not exist
	fmt.Println("Before delete where key exist")
	delete(m, "a")
	fmt.Printf("After delete where key exist %v \n", m)

	// Thats how u can iterate over map
	// for k, v := range m {

	// }
}

// Map is NOT Thread-Safe
// throws error fatal error: concurrent map writes

// Safe alternatives
	// sync.Mutex
	// sync.RWMutex
	// sync.Map

func MapNotThreadSafe() {
	m := make(map[string]int)
	for range 50 {
		go func() { m["a"] = 1 }()
		go func() { m["b"] = 2 }()
	}
}