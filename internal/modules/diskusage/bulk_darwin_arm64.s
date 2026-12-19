// The C library's getattrlistbulk, called as golang.org/x/sys/unix calls
// the others (bulk_darwin.go).

#include "textflag.h"

TEXT libc_getattrlistbulk_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_getattrlistbulk(SB)

GLOBL	·bulkTrampoline(SB), RODATA, $8
DATA	·bulkTrampoline(SB)/8, $libc_getattrlistbulk_trampoline<>(SB)
