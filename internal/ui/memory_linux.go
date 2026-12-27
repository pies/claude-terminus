package ui

/*
#include <malloc.h>

static int c_memory(void) { struct mallinfo2 m = mallinfo2(); return (int) ((m.uordblks + m.hblkhd) >> 20); }
*/
import "C"

// giveBack returns what C's allocator has free to the system.
func giveBack() { C.malloc_trim(0) }

// cMemory is what C code (GTK) uses, in MB.
func cMemory() int { return int(C.c_memory()) }
