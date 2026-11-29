// минимальный писатель JVM class-файлов: пул констант,
// поля, методы с атрибутом Code. Достаточен для кодогенерации Funny

package classfile

import (
	"encoding/binary"
	"math"
	"unicode/utf8"
)

const (
	tagUtf8        = 1
	tagInteger     = 3
	tagClass       = 7
	tagString      = 8
	tagFieldref    = 9
	tagMethodref   = 10
	tagNameAndType = 12
)

// пул констант класса с дедупликацией записей
type ConstPool struct {
	data  []byte
	count uint16
	index map[string]uint16
}

func NewConstPool() *ConstPool {
	return &ConstPool{count: 1, index: map[string]uint16{}}
}

func (cp *ConstPool) add(key string, entry []byte) uint16 {
	if i, ok := cp.index[key]; ok {
		return i
	}
	if cp.count == math.MaxUint16 {
		panic("classfile: constant pool overflow")
	}
	i := cp.count
	cp.count++
	cp.data = append(cp.data, entry...)
	cp.index[key] = i
	return i
}

func u2(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }
func u4(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }

func encodeModifiedUTF8(s string) []byte {
	var out []byte
	for _, r := range s {
		switch {
		case r == 0:
			out = append(out, 0xC0, 0x80)
		case r < 0x80:
			out = append(out, byte(r))
		case r < 0x800:
			out = append(out, 0xC0|byte(r>>6), 0x80|byte(r&0x3F))
		case r < 0x10000:
			out = append(out, 0xE0|byte(r>>12), 0x80|byte((r>>6)&0x3F), 0x80|byte(r&0x3F))
		default:
			var buf [2]uint16
			r -= 0x10000
			buf[0] = 0xD800 + uint16(r>>10)
			buf[1] = 0xDC00 + uint16(r&0x3FF)
			for _, u := range buf {
				out = append(out, 0xE0|byte(u>>12), 0x80|byte((u>>6)&0x3F), 0x80|byte(u&0x3F))
			}
		}
	}
	_ = utf8.RuneError
	return out
}

func (cp *ConstPool) Utf8(s string) uint16 {
	enc := encodeModifiedUTF8(s)
	e := append([]byte{tagUtf8}, u2(uint16(len(enc)))...)
	e = append(e, enc...)
	return cp.add("U"+s, e)
}

func (cp *ConstPool) Integer(v int32) uint16 {
	e := append([]byte{tagInteger}, u4(uint32(v))...)
	return cp.add("I"+string(u4(uint32(v))), e)
}

func (cp *ConstPool) Class(internalName string) uint16 {
	n := cp.Utf8(internalName)
	return cp.add("C"+internalName, append([]byte{tagClass}, u2(n)...))
}

func (cp *ConstPool) String(s string) uint16 {
	n := cp.Utf8(s)
	return cp.add("S"+s, append([]byte{tagString}, u2(n)...))
}

func (cp *ConstPool) NameAndType(name, desc string) uint16 {
	n, d := cp.Utf8(name), cp.Utf8(desc)
	e := append([]byte{tagNameAndType}, u2(n)...)
	e = append(e, u2(d)...)
	return cp.add("N"+name+":"+desc, e)
}

func (cp *ConstPool) member(tag byte, class, name, desc string) uint16 {
	c, nt := cp.Class(class), cp.NameAndType(name, desc)
	e := append([]byte{tag}, u2(c)...)
	e = append(e, u2(nt)...)
	return cp.add(string(rune('A'+tag))+class+"."+name+":"+desc, e)
}

func (cp *ConstPool) Field(class, name, desc string) uint16 {
	return cp.member(tagFieldref, class, name, desc)
}

func (cp *ConstPool) Method(class, name, desc string) uint16 {
	return cp.member(tagMethodref, class, name, desc)
}
