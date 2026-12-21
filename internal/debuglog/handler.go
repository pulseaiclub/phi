package debuglog

import "sync"

// ErrorHandler handles errors that cannot be recovered from locally.
type ErrorHandler interface {
	Handle(error)
}

// ErrorHandlerFunc adapts a function to ErrorHandler.
type ErrorHandlerFunc func(error)

var _ ErrorHandler = ErrorHandlerFunc(nil)

// Handle calls f with err.
func (f ErrorHandlerFunc) Handle(err error) {
	if f != nil {
		f(err)
	}
}

var (
	handlerMu sync.RWMutex
	handler   ErrorHandler = ErrorHandlerFunc(writeError)
)

// GetErrorHandler returns the current debug error handler.
func GetErrorHandler() ErrorHandler {
	handlerMu.RLock()
	defer handlerMu.RUnlock()
	return handler
}

// SetErrorHandler replaces the debug error handler. A nil handler restores the
// default file-backed handler.
func SetErrorHandler(h ErrorHandler) {
	if h == nil {
		h = ErrorHandlerFunc(writeError)
	}
	handlerMu.Lock()
	handler = h
	handlerMu.Unlock()
}

// Handle forwards err to the current debug error handler.
func Handle(err error) {
	GetErrorHandler().Handle(err)
}
