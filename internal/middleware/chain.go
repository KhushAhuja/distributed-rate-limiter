package middleware

import "net/http"

type Func func(http.Handler) http.Handler

type Chain struct {
	stack []Func
}

func NewChain(fns ...Func) *Chain {
	return &Chain{stack: fns}
}

func (c *Chain) Then(handler http.Handler) http.Handler {
	for i := len(c.stack) - 1; i >= 0; i-- {
		handler = c.stack[i](handler)
	}
	return handler
}

func (c *Chain) ThenFunc(fn http.HandlerFunc) http.Handler {
	return c.Then(fn)
}

func (c *Chain) Append(fns ...Func) *Chain {
	merged := make([]Func, 0, len(c.stack)+len(fns))
	merged = append(merged, c.stack...)
	merged = append(merged, fns...)
	return &Chain{stack: merged}
}
