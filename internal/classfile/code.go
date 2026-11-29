package classfile

import (
	"fmt"
	"strings"
)

// Коды операций JVM, используемые кодогенератором
const (
	AconstNull    = 0x01
	Iconst0       = 0x03
	Bipush        = 0x10
	Sipush        = 0x11
	Ldc           = 0x12
	LdcW          = 0x13
	Iload         = 0x15
	Aload         = 0x19
	Iload0        = 0x1a
	Aload0        = 0x2a
	Iaload        = 0x2e
	Aaload        = 0x32
	Istore        = 0x36
	Astore        = 0x3a
	Istore0       = 0x3b
	Astore0       = 0x4b
	Iastore       = 0x4f
	Aastore       = 0x53
	Pop           = 0x57
	Dup           = 0x59
	Swap          = 0x5f
	Iadd          = 0x60
	Isub          = 0x64
	Imul          = 0x68
	Idiv          = 0x6c
	Irem          = 0x70
	Ineg          = 0x74
	Iand          = 0x7e
	Ior           = 0x80
	Ixor          = 0x82
	Ifeq          = 0x99
	Ifne          = 0x9a
	Iflt          = 0x9b
	Ifge          = 0x9c
	Ifgt          = 0x9d
	Ifle          = 0x9e
	IfIcmpeq      = 0x9f
	IfIcmpne      = 0xa0
	IfIcmplt      = 0xa1
	IfIcmpge      = 0xa2
	IfIcmpgt      = 0xa3
	IfIcmple      = 0xa4
	Goto          = 0xa7
	Ireturn       = 0xac
	Areturn       = 0xb0
	Return        = 0xb1
	Getstatic     = 0xb2
	Invokevirtual = 0xb6
	Invokespecial = 0xb7
	Invokestatic  = 0xb8
	New           = 0xbb
	Newarray      = 0xbc
	Anewarray     = 0xbd
	Arraylength   = 0xbe
	Athrow        = 0xbf
	Checkcast     = 0xc0
	Wide          = 0xc4

	TInt = 10
)

type Label struct {
	pos   int
	depth int
	refs  []labelRef
}

type labelRef struct {
	at   int
	wide bool
}

type Code struct {
	cp        *ConstPool
	buf       []byte
	cur, max  int
	maxLocals int
	dead      bool
	err       error
}

func (c *Code) fail(format string, a ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, a...)
	}
}

func (c *Code) adjust(delta int) {
	c.cur += delta
	if c.cur < 0 {
		c.fail("stack underflow at offset %d", len(c.buf))
		c.cur = 0
	}
	if c.cur > c.max {
		c.max = c.cur
	}
}

func (c *Code) emit(bs ...byte) { c.buf = append(c.buf, bs...); c.dead = false }

func (c *Code) NewLabel() *Label { return &Label{pos: -1, depth: -1} }

func (c *Code) Mark(l *Label) {
	if l.pos >= 0 {
		c.fail("label marked twice")
		return
	}
	if c.dead {

		if l.depth >= 0 {
			c.cur = l.depth
		} else {
			c.cur = 0
		}
	} else if l.depth < 0 {
		l.depth = c.cur
	}
	l.pos = len(c.buf)

	c.dead = false
	for _, r := range l.refs {
		c.patch(r, l.pos)
	}
	l.refs = nil
}

func (c *Code) patch(r labelRef, target int) {
	off := target - r.at
	if off > 32767 || off < -32768 {
		c.fail("branch offset %d does not fit into 16 bits (method too large)", off)
		return
	}
	c.buf[r.at+1] = byte(off >> 8)
	c.buf[r.at+2] = byte(off)
}

// Jump эмитирует переход (goto или if*) на метку l
func (c *Code) Jump(op byte, l *Label) {
	switch {
	case op == Goto:
	case op >= Ifeq && op <= Ifle:
		c.adjust(-1)
	case op >= IfIcmpeq && op <= IfIcmple:
		c.adjust(-2)
	default:
		c.fail("not a jump opcode: 0x%02x", op)
	}
	if l.depth < 0 {
		l.depth = c.cur
	}
	at := len(c.buf)
	c.emit(op, 0, 0)
	if l.pos >= 0 {
		c.patch(labelRef{at: at}, l.pos)
	} else {
		l.refs = append(l.refs, labelRef{at: at})
	}
	if op == Goto {
		c.dead = true
	}
}

func (c *Code) Op(op byte, delta int) {
	c.adjust(delta)
	c.emit(op)
	switch op {
	case Ireturn, Areturn, Return, Athrow:
		c.dead = true
	}
}

func (c *Code) Iconst(v int32) {
	switch {
	case v >= -1 && v <= 5:
		c.adjust(1)
		c.emit(byte(Iconst0 + int(v)))
	case v >= -128 && v <= 127:
		c.adjust(1)
		c.emit(Bipush, byte(v))
	case v >= -32768 && v <= 32767:
		c.adjust(1)
		c.emit(Sipush, byte(v>>8), byte(v))
	default:
		c.adjust(1)
		c.ldc(c.cp.Integer(v))
	}
}

func (c *Code) ldc(idx uint16) {
	if idx <= 255 {
		c.emit(Ldc, byte(idx))
	} else {
		c.emit(LdcW, byte(idx>>8), byte(idx))
	}
}

func (c *Code) LdcClass(internalName string) {
	c.adjust(1)
	c.ldc(c.cp.Class(internalName))
}

func (c *Code) LdcString(s string) {
	c.adjust(1)
	c.ldc(c.cp.String(s))
}

func (c *Code) local(short, long byte, n int, delta int) {
	if n < 0 || n > 65535 {
		c.fail("bad local index %d", n)
		return
	}
	if n+1 > c.maxLocals {
		c.maxLocals = n + 1
	}
	c.adjust(delta)
	switch {
	case n <= 3:
		c.emit(short + byte(n))
	case n <= 255:
		c.emit(long, byte(n))
	default:
		c.emit(Wide, long, byte(n>>8), byte(n))
	}
}

func (c *Code) ILoad(n int)  { c.local(Iload0, Iload, n, 1) }
func (c *Code) ALoad(n int)  { c.local(Aload0, Aload, n, 1) }
func (c *Code) IStore(n int) { c.local(Istore0, Istore, n, -1) }
func (c *Code) AStore(n int) { c.local(Astore0, Astore, n, -1) }

func descriptorStack(desc string) (args int, ret int, err error) {
	if !strings.HasPrefix(desc, "(") {
		return 0, 0, fmt.Errorf("bad descriptor %q", desc)
	}
	i := 1
	for i < len(desc) && desc[i] != ')' {
		for desc[i] == '[' {
			i++
		}
		if desc[i] == 'L' {
			j := strings.IndexByte(desc[i:], ';')
			if j < 0 {
				return 0, 0, fmt.Errorf("bad descriptor %q", desc)
			}
			i += j
		}
		i++
		args++
	}
	if i >= len(desc) {
		return 0, 0, fmt.Errorf("bad descriptor %q", desc)
	}
	if desc[i+1] != 'V' {
		ret = 1
	}
	return args, ret, nil
}

func (c *Code) Invoke(kind byte, class, name, desc string) {
	args, ret, err := descriptorStack(desc)
	if err != nil {
		c.fail("%v", err)
		return
	}
	delta := ret - args
	if kind != Invokestatic {
		delta-- // this
	}
	c.adjust(delta)
	idx := c.cp.Method(class, name, desc)
	c.emit(kind, byte(idx>>8), byte(idx))
}

// Type-операции: New, Checkcast, Anewarray
func (c *Code) TypeOp(op byte, class string, delta int) {
	c.adjust(delta)
	idx := c.cp.Class(class)
	c.emit(op, byte(idx>>8), byte(idx))
}

// эмитирует newarray int
func (c *Code) NewIntArray() {
	c.adjust(0)
	c.emit(Newarray, TInt)
}
