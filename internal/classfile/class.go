package classfile

import (
	"bytes"
	"fmt"
)

const (
	AccPublic = 0x0001
	AccStatic = 0x0008
	AccFinal  = 0x0010
	AccSuper  = 0x0020
)

// версия формата class-файла (49 = Java 5)
const DefaultMajor = 49

type Method struct {
	Access uint16
	Name   string
	Desc   string
	code   *Code
}

// генерируемый класс
type Class struct {
	Name    string
	Super   string
	Access  uint16
	Major   uint16
	cp      *ConstPool
	methods []*Method
}

func NewClass(name string) *Class {
	return &Class{
		Name:   name,
		Super:  "java/lang/Object",
		Access: AccPublic | AccFinal | AccSuper,
		Major:  DefaultMajor,
		cp:     NewConstPool(),
	}
}

// добавляет метод и возвращает построитель его кода
func (cl *Class) AddMethod(access uint16, name, desc string) *Code {
	m := &Method{Access: access, Name: name, Desc: desc, code: &Code{cp: cl.cp}}
	cl.methods = append(cl.methods, m)
	return m.code
}

// резервирует локальные переменные под аргументы метода
func (c *Code) ReserveLocals(n int) {
	if n > c.maxLocals {
		c.maxLocals = n
	}
}

// сериализует класс
func (cl *Class) Bytes() ([]byte, error) {
	// записи пула, нужные структуре класса, добавляем до сериализации пула
	thisIdx := cl.cp.Class(cl.Name)
	superIdx := cl.cp.Class(cl.Super)
	codeAttr := cl.cp.Utf8("Code")

	var body bytes.Buffer
	body.Write(u2(cl.Access))
	body.Write(u2(thisIdx))
	body.Write(u2(superIdx))
	body.Write(u2(0)) // интерфейсы
	body.Write(u2(0)) // поля
	body.Write(u2(uint16(len(cl.methods))))
	for _, m := range cl.methods {
		c := m.code
		if c.err != nil {
			return nil, fmt.Errorf("method %s%s: %w", m.Name, m.Desc, c.err)
		}
		if len(c.buf) == 0 {
			return nil, fmt.Errorf("method %s%s: empty code", m.Name, m.Desc)
		}
		if len(c.buf) > 65535 {
			return nil, fmt.Errorf("method %s%s: code too large (%d bytes)", m.Name, m.Desc, len(c.buf))
		}
		body.Write(u2(m.Access))
		body.Write(u2(cl.cp.Utf8(m.Name)))
		body.Write(u2(cl.cp.Utf8(m.Desc)))
		body.Write(u2(1))
		body.Write(u2(codeAttr))
		body.Write(u4(uint32(2 + 2 + 4 + len(c.buf) + 2 + 2)))
		body.Write(u2(uint16(c.max)))
		body.Write(u2(uint16(c.maxLocals)))
		body.Write(u4(uint32(len(c.buf))))
		body.Write(c.buf)
		body.Write(u2(0)) // таблица исключений
		body.Write(u2(0))
	}
	body.Write(u2(0)) // атрибуты класса

	var out bytes.Buffer
	out.Write([]byte{0xCA, 0xFE, 0xBA, 0xBE})
	out.Write(u2(0)) // minor
	out.Write(u2(cl.Major))
	out.Write(u2(cl.cp.count))
	out.Write(cl.cp.data)
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
