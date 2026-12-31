//go:build amd64 && !purego && !race && !msan && !asan

#include "textflag.h"

// func sameBits(a, b *world.GlobalTransform) bool
TEXT ·sameBits(SB), NOSPLIT, $0-17
	MOVQ a+0(FP), AX
	MOVQ b+8(FP), CX

	// Moving roots frequently differ in the first two position lanes.
	MOVQ (AX), DX
	CMPQ DX, (CX)
	JNE different

	// Compare the remaining 32 bytes without assuming alignment or
	// reading into the next pose. Every byte must match in both blocks.
	MOVOU 8(AX), X0
	MOVOU 8(CX), X1
	MOVOU 24(AX), X2
	MOVOU 24(CX), X3
	PCMPEQB X1, X0
	PCMPEQB X3, X2
	PAND X2, X0
	PMOVMSKB X0, AX
	CMPQ AX, $65535
	SETEQ ret+16(FP)
	RET
different:
	MOVB $0, ret+16(FP)
	RET
