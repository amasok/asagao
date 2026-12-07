package i18n

import (
	"fmt"
	"reflect"
)

// Localizer is an error that can write itself in a given language.
type Localizer interface {
	Localize(l Lang) string
}

// Error is an error made of a pair and its arguments, written in the
// language of whoever shows it. An argument at a %w of the Japanese text is
// what Unwrap returns.
type Error struct {
	Text Text
	Args []any
	// n chooses the English form of a pair made with NewN when counted (ErrorfN).
	n       int
	counted bool
}

// multiError is an Error with two or more %w; its Unwrap returns []error. errors.As
// to *Error does not find it (use Localizer, or errors.Is on what it wraps).
type multiError struct{ e *Error }

func (m *multiError) Error() string          { return m.e.Error() }
func (m *multiError) Localize(l Lang) string { return m.e.Localize(l) }

// Errorf makes an error from t and args. Like fmt.Errorf, the arguments at
// %w (anywhere in the text, any number of them) are wrapped, so errors.Is
// and errors.As see them.
func Errorf(t Text, args ...any) error {
	e := &Error{Text: t, Args: args}
	if len(e.wrapped()) > 1 {
		return &multiError{e}
	}
	return e
}

// ErrorfN is Errorf that picks the English singular when n is 1, like Text.N.
// n only chooses the form; pass the count again in args if the text shows it.
func ErrorfN(t Text, n int, args ...any) error {
	e := &Error{Text: t, Args: args, n: n, counted: true}
	if len(e.wrapped()) > 1 {
		return &multiError{e}
	}
	return e
}

// Error writes the error in Default().
func (e *Error) Error() string { return e.Localize(Default()) }

// Localize writes the error in l. %w is written as %s, every error
// argument is written with Message(l, arg), and every pair argument (Text)
// in l.
func (e *Error) Localize(l Lang) string {
	if e == nil {
		return "<nil>"
	}
	format := e.Text.In(l)
	if e.counted {
		format = e.Text.form(l, e.n)
	}
	args := make([]any, len(e.Args))
	for i, a := range e.Args {
		if err, ok := a.(error); ok && err != nil {
			args[i] = Message(l, err)
		} else if t, ok := a.(Text); ok {
			args[i] = t.In(l)
		} else {
			args[i] = a
		}
	}
	return fmt.Sprintf(replaceW(format), args...)
}

// Unwrap returns the argument at the %w (the first one if e has several and
// was not made by Errorf).
func (e *Error) Unwrap() error {
	if ws := e.wrapped(); len(ws) > 0 {
		return ws[0]
	}
	return nil
}

// Unwrap returns every argument at a %w.
func (m *multiError) Unwrap() []error { return m.e.wrapped() }

// wrapped returns the error arguments at the %w of the Japanese text.
func (e *Error) wrapped() []error {
	var out []error
	for i, k := range verbs(e.Text.ja) {
		if k != "w" || i >= len(e.Args) {
			continue
		}
		if err, ok := e.Args[i].(error); ok && err != nil {
			out = append(out, err)
		}
	}
	return out
}

// replaceW turns each %w verb of format into %s (flags and indexes kept).
func replaceW(format string) string {
	b := []byte(format)
	for i := 0; i < len(b); i++ {
		if b[i] != '%' {
			continue
		}
		i++
		if i < len(b) && b[i] == '%' {
			continue
		}
		for i < len(b) && isFlagOrIndex(b[i]) {
			i++
		}
		if i < len(b) && b[i] == 'w' {
			b[i] = 's'
		}
	}
	return string(b)
}

func isFlagOrIndex(c byte) bool {
	switch {
	case c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '+', '-', '#', ' ', '.', '[', ']', '*':
		return true
	}
	return false
}

// Message writes err in l for the user: in l when the outermost error has
// Localize, as err.Error() otherwise (wrapped errors are not dug out).
func Message(l Lang, err error) (s string) {
	if err == nil {
		return ""
	}
	// A nil pointer whose method panics is written "<nil>", as fmt does.
	if v := reflect.ValueOf(err); v.Kind() == reflect.Pointer && v.IsNil() {
		defer func() {
			if r := recover(); r != nil {
				s = "<nil>"
			}
		}()
	}
	if lz, ok := err.(Localizer); ok {
		return lz.Localize(l)
	}
	return err.Error()
}
