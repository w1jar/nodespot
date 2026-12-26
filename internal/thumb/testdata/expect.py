"""Adds to each program on the input what it does, according to Unicorn.

See thumb_test.go. Needs the Python package unicorn.
"""

import struct
import sys
import zlib

from unicorn import UC_ARCH_ARM, UC_MODE_MCLASS, UC_MODE_THUMB, Uc, UcError
from unicorn.arm_const import *

ROM, RAM = 0x08000000, 0x20000000
CODE, DATA, WINDOW = ROM + 0x100, RAM + 0x1000, 0x400
SPECIAL = [0, 1, 0xFFFFFFFF, 0x7FFFFFFF, 0x80000000, 0x8000, 0xFFFF, 0x7FFF]
REGS = [UC_ARM_REG_R0 + i for i in range(13)] + [UC_ARM_REG_SP, UC_ARM_REG_LR]


def numbers(x):
    while True:
        x ^= x << 13 & 0xFFFFFFFF
        x ^= x >> 17
        x ^= x << 5 & 0xFFFFFFFF
        yield x


for line in sys.stdin:
    if len(line.split()) != 4 or line.startswith("-"):
        continue  # what go test says
    text, seed, pointers, indexes = line.split()
    code = bytes.fromhex(text)
    pointers, indexes = int(pointers, 16), int(indexes, 16)
    x = numbers(int(seed, 16))
    u = Uc(UC_ARCH_ARM, UC_MODE_THUMB | UC_MODE_MCLASS)
    u.ctl_set_cpu_model(UC_CPU_ARM_CORTEX_M4)
    u.mem_map(ROM, 0x1000)
    u.mem_map(RAM, 0x30000)
    u.mem_write(CODE, code + b"\x70\x47")
    for i, reg in enumerate(REGS):
        v, k = next(x), next(x)
        if k & 3 == 0:
            v = SPECIAL[k >> 2 & 7]
        if pointers >> i & 1 or i == 13:
            v = DATA + (v & 0xFC)
        elif indexes >> i & 1:
            v &= 31
        u.reg_write(reg, v)
    nz = [0, 4, 8][(next(x) >> 8) % 3]
    c, v = next(x) >> 9 & 1, next(x) >> 31
    u.reg_write(UC_ARM_REG_XPSR, (nz | c << 1 | v) << 28 | 1 << 24)
    u.mem_write(DATA - WINDOW // 2, b"".join(struct.pack("<I", next(x)) for _ in range(WINDOW // 4)))
    try:
        u.emu_start(CODE | 1, CODE + len(code))
    except UcError as e:
        print("%s: %s" % (line.strip(), e), file=sys.stderr)
        continue
    b = b"".join(struct.pack("<I", u.reg_read(r)) for r in REGS)
    b += struct.pack("<I", u.reg_read(UC_ARM_REG_XPSR) >> 28)
    b += bytes(u.mem_read(DATA - WINDOW // 2, WINDOW))
    print(text, seed, "%x %x %08x" % (pointers, indexes, zlib.crc32(b)))
