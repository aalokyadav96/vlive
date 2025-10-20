package middleware

import (
	"github.com/julienschmidt/httprouter"
)

// Middleware signature for httprouter handlers
type Middleware func(httprouter.Handle) httprouter.Handle

// Chain composes middlewares left-to-right
func Chain(middlewares ...Middleware) Middleware {
	return func(final httprouter.Handle) httprouter.Handle {
		for i := len(middlewares) - 1; i >= 0; i-- {
			final = middlewares[i](final)
		}
		return final
	}
}
