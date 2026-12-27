package ui

/*
#include <malloc.h>

static size_t c_memory(void) { struct mallinfo2 m = mallinfo2(); return m.uordblks + m.hblkhd; }
*/
import "C"

// giveBack returns what C's allocator has free to the system.
func giveBack() { C.malloc_trim(0) }

// cMemory is what C code (GTK) uses, in bytes.
func cMemory() int { return int(C.c_memory()) }
