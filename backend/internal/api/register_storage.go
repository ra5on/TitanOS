package api

// registerStorage registers the routes of volumes, disks, SMART, disk tests and snapshots.
func (s *Server) registerStorage(mux *routeMux) {
	// Everyone may see the volumes; only administrators may change disks.
	s.operationsRoutes(mux)
	s.storageArea().register(mux, s.guards())
	mux.HandleFunc("DELETE /api/v1/storage/volumes/{name}", s.requireHeavyAdmin(s.volumeUseArea().handleDeleteVolume))
	// 1.78: the checks of a volume planned again from the step after creating.
	mux.HandleFunc("POST /api/v1/storage/volumes/{name}/checks", s.requireAdmin(s.volumeUseArea().handleVolumeChecks))
	s.storageCryptArea().register(mux, s.guards())
}
