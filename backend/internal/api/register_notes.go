package api

// registerNotes registers Notizen (1.56, notes.go): a web session of this
// node only, none in publicRoutes or the tool catalog.
func (s *Server) registerNotes(mux *routeMux) {
	s.notesArea().register(mux, s.guards())
}
