package classfile

import (
	"encoding/binary"
	"testing"
)

func TestClassHeaderAndVersion(t *testing.T) {
	cl := NewClass("T")
	c := cl.AddMethod(AccPublic|AccStatic, "f", "()I")
	c.Iconst(7)
	c.Op(Ireturn, -1)
	b, err := cl.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint32(b) != 0xCAFEBABE {
		t.Fatal("bad magic")
	}
	if major := binary.BigEndian.Uint16(b[6:]); major != DefaultMajor {
		t.Fatalf("major = %d", major)
	}
}

func TestIconstPicksShortestEncoding(t *testing.T) {
	cases := []struct {
		v    int32
		size int
	}{{-1, 1}, {0, 1}, {5, 1}, {6, 2}, {-128, 2}, {128, 3}, {32767, 3}, {32768, 2 /* ldc */}, {-2147483648, 2}}
	for _, c := range cases {
		code := &Code{cp: NewConstPool()}
		code.Iconst(c.v)
		if len(code.buf) != c.size {
			t.Errorf("Iconst(%d): %d bytes, want %d", c.v, len(code.buf), c.size)
		}
		if code.max != 1 {
			t.Errorf("Iconst(%d): max stack %d", c.v, code.max)
		}
	}
}

func TestLocalsUseShortForms(t *testing.T) {
	code := &Code{cp: NewConstPool()}
	code.ILoad(2)
	code.ILoad(200)
	code.ILoad(300)
	if len(code.buf) != 1+2+4 {
		t.Fatalf("unexpected encoding % x", code.buf)
	}
	if code.maxLocals != 301 {
		t.Fatalf("maxLocals = %d", code.maxLocals)
	}
}

func TestForwardAndBackwardJumps(t *testing.T) {
	code := &Code{cp: NewConstPool()}
	top, end := code.NewLabel(), code.NewLabel()
	code.Mark(top)
	code.Iconst(0)
	code.Jump(Ifeq, end) // вперёд
	code.Jump(Goto, top) // назад
	code.Mark(end)
	code.Op(Return, 0)
	if code.err != nil {
		t.Fatal(code.err)
	}
	// iconst_0 | ifeq +6 | goto -4 | return
	want := []byte{Iconst0, Ifeq, 0, 6, Goto, 0xff, 0xfc, Return}
	for i := range want {
		if code.buf[i] != want[i] {
			t.Fatalf("code = % x, want % x", code.buf, want)
		}
	}
}

func TestStackDepthFromDescriptor(t *testing.T) {
	code := &Code{cp: NewConstPool()}
	code.Iconst(1)
	code.Iconst(2)
	code.Invoke(Invokestatic, "T", "f", "(II)I")
	if code.cur != 1 || code.max != 2 {
		t.Fatalf("cur=%d max=%d", code.cur, code.max)
	}
	code.Invoke(Invokevirtual, "T", "g", "(I)I") // this + 1 аргумент -> 1 результат
	if code.err == nil && code.cur != 0 {
		t.Fatalf("virtual call: cur=%d", code.cur)
	}
}

func TestStackUnderflowIsReported(t *testing.T) {
	cl := NewClass("T")
	c := cl.AddMethod(AccPublic|AccStatic, "f", "()V")
	c.Op(Iadd, -1)
	c.Op(Return, 0)
	if _, err := cl.Bytes(); err == nil {
		t.Fatal("expected underflow error")
	}
}

func TestConstPoolDeduplicates(t *testing.T) {
	cp := NewConstPool()
	if cp.Utf8("a") != cp.Utf8("a") || cp.Class("X") != cp.Class("X") || cp.Method("X", "m", "()V") != cp.Method("X", "m", "()V") {
		t.Fatal("entries must be deduplicated")
	}
}

func TestModifiedUTF8(t *testing.T) {
	got := encodeModifiedUTF8("a\x00é")
	want := []byte{'a', 0xC0, 0x80, 0xC3, 0xA9}
	if string(got) != string(want) {
		t.Fatalf("% x", got)
	}
}
