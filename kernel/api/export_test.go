package api

import "log"

// The details of a timeout's answer: one for a read, one for a change.
const (
	TimeoutOfARead   = timeoutOfARead
	TimeoutOfAChange = timeoutOfAChange
)

// ErrorLogForTest is the logger the server's own http.Server writes its complaints to.
func (s *Server) ErrorLogForTest() *log.Logger { return s.srv.ErrorLog }
