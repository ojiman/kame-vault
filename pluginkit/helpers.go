package pluginkit

import "errors"

var errNotImplemented = errors.New("not implemented")

// DecodeCP932 decodes Shift_JIS (CP932) text. It fails on bytes that are not
// valid CP932, and the error names the line of the first bad byte.
func DecodeCP932(b []byte) (string, error) { return "", errNotImplemented }

// ParseYen parses a yen amount: "1,234", "-500", "−500", "▲500", "１２３".
func ParseYen(s string) (int64, error) { return 0, errNotImplemented }

// ParseDate parses s with a time package layout such as "2006/01/02".
func ParseDate(s, layout string) (Date, error) { return Date{}, errNotImplemented }
